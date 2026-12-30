// 从 ip2region 官方仓库的同一提交下载并校验两份离线数据库。
package main

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	"gozen.com/framework/internal/pkg/codegen"
)

const (
	dataDir = "internal/pkg/ip2region/data"
	repo    = "lionsoul2014/ip2region"
	api     = "https://api.github.com/repos/" + repo
	raw     = "https://raw.githubusercontent.com/" + repo
)

type blob struct {
	Name string
	SHA  string
	Size int64
}

func main() {
	client := &http.Client{Timeout: 3 * time.Minute}
	if err := update(client, dataDir); err != nil {
		fmt.Fprintln(os.Stderr, "更新 ip2region 失败:", err)
		os.Exit(1)
	}
	fmt.Println("两份 xdb 和 SHA256SUMS 已更新，重新构建使用该数据的程序后生效。")
}

func update(client *http.Client, dir string) error {
	_, unlock, err := codegen.OpenProject(dir)
	if err != nil {
		return err
	}
	defer unlock()

	// 固定数据目录最近一次变更，避免下载期间上游分支移动。
	var commits []struct{ SHA string }
	if err := getJSON(client, api+"/commits?path=data&per_page=1", &commits); err != nil {
		return err
	}
	if len(commits) != 1 || len(commits[0].SHA) != 40 {
		return errors.New("未获取到有效的上游提交")
	}
	ref := commits[0].SHA
	if _, err := hex.DecodeString(ref); err != nil {
		return fmt.Errorf("上游提交格式错误: %w", err)
	}
	var files []blob
	if err := getJSON(client, api+"/contents/data?ref="+ref, &files); err != nil {
		return err
	}

	stage, err := os.MkdirTemp(dir, ".update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	var sums strings.Builder
	fmt.Fprintf(&sums, "# 数据来源 https://github.com/%s/tree/%s/data\n", repo, ref)
	fmt.Print(sums.String())
	var names []string
	for _, db := range []struct {
		version *xdb.Version
		ip      string
	}{{xdb.IPv4, "8.8.8.8"}, {xdb.IPv6, "2001:4860:4860::8888"}} {
		name := fmt.Sprintf("ip2region_v%d.xdb", db.version.Id)
		var file blob
		for _, f := range files {
			if f.Name == name {
				file = f
				break
			}
		}
		if file.Size <= xdb.XdbBufferMinBytes || file.Size > 100<<20 || len(file.SHA) != 40 {
			return fmt.Errorf("官方清单缺少 %s 或文件信息异常", name)
		}
		path := filepath.Join(stage, name)
		fmt.Println("正在下载", name)
		sum, err := download(client, raw+"/"+ref+"/data/"+name, path, file)
		if err != nil {
			return fmt.Errorf("下载 %s 失败: %w", name, err)
		}
		if err := verify(path, db.version, db.ip); err != nil {
			return fmt.Errorf("校验 %s 失败: %w", name, err)
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum, name)
		fmt.Printf("%s 校验通过，SHA-256 %s\n", name, sum)
		names = append(names, name)
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		return err
	}
	return install(dir, stage, append(names, "SHA256SUMS"))
}

func get(client *http.Client, url string) (io.ReadCloser, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s 返回 %s", url, resp.Status)
	}
	return resp.Body, nil
}

func getJSON(client *http.Client, url string, dest any) error {
	body, err := get(client, url)
	if err != nil {
		return err
	}
	defer body.Close()
	return json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(dest)
}

func download(client *http.Client, url, path string, file blob) (string, error) {
	body, err := get(client, url)
	if err != nil {
		return "", err
	}
	defer body.Close()
	out, err := os.Create(path)
	if err != nil {
		return "", err
	}
	// GitHub 的文件对象 ID 包含 Git 对象头，另算文件本身的 SHA-256 供离线复核。
	git, sum := sha1.New(), sha256.New()
	fmt.Fprintf(git, "blob %d\x00", file.Size)
	n, err := io.Copy(io.MultiWriter(out, git, sum), io.LimitReader(body, file.Size+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return "", err
	}
	if n != file.Size || hex.EncodeToString(git.Sum(nil)) != file.SHA {
		return "", errors.New("文件大小或 Git 对象 ID 与官方清单不一致")
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func verify(path string, version *xdb.Version, ip string) error {
	if err := xdb.VerifyFromFile(path); err != nil {
		return err
	}
	header, err := xdb.LoadHeaderFromFile(path)
	if err != nil {
		return err
	}
	actual, err := xdb.VersionFromHeader(header)
	if err != nil {
		return err
	}
	if actual.Id != version.Id {
		return fmt.Errorf("期望 %s，实际为 %s", version.Name, actual.Name)
	}
	searcher, err := xdb.NewWithFileOnly(version, path)
	if err != nil {
		return err
	}
	defer searcher.Close()
	region, err := searcher.Search(ip)
	if err != nil {
		return err
	}
	if strings.Count(region, "|") != 4 {
		return fmt.Errorf("试查 %s 未返回五字段记录", ip)
	}
	return nil
}

// 逐个原子替换，保留旧文件的硬链接，后续替换失败时按相反顺序恢复。
func install(dir, stage string, names []string) (err error) {
	for _, name := range names {
		dst, backup := filepath.Join(dir, name), filepath.Join(stage, name+".old")
		linkErr := os.Link(dst, backup)
		if linkErr != nil && !errors.Is(linkErr, os.ErrNotExist) {
			return linkErr
		}
		if err := os.Rename(filepath.Join(stage, name), dst); err != nil {
			return err
		}
		defer func() {
			if err == nil {
				return
			}
			if linkErr == nil {
				err = errors.Join(err, os.Rename(backup, dst))
			} else {
				err = errors.Join(err, os.Remove(dst))
			}
		}()
	}
	return nil
}
