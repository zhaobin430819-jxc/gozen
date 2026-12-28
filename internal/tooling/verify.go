package tooling

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const sumFile = "SHA256SUMS"

// Verify 从实际目录重新生成清单，避免跟随外部清单中的任意路径。
func Verify(dir, output string) (int, error) {
	base := resolve(dir, output)
	want, count, err := checksums(base)
	if err != nil {
		return 0, err
	}
	got, err := os.ReadFile(filepath.Join(base, sumFile))
	if err != nil {
		return 0, err
	}
	if !bytes.Equal(got, want) {
		return 0, fmt.Errorf("%s 与实际产物不一致", sumFile)
	}
	return count, nil
}

func checksums(base string) ([]byte, int, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, 0, err
	}
	var sums bytes.Buffer
	var commands []string
	var count int
	for _, entry := range entries {
		folder := entry.Name()
		if folder == sumFile && entry.Type().IsRegular() {
			continue
		}
		system, arch, _ := strings.Cut(folder, "-")
		if !entry.IsDir() || !slices.Contains(Targets(), system+"/"+arch) {
			return nil, 0, fmt.Errorf("未知产物目录或文件: %s", folder)
		}
		files, err := os.ReadDir(filepath.Join(base, folder))
		if err != nil {
			return nil, 0, err
		}
		var names []string
		for _, file := range files {
			name := file.Name()
			rel := folder + "/" + name
			if !file.Type().IsRegular() || !commandName(name) {
				return nil, 0, fmt.Errorf("无效的产物: %s", rel)
			}
			sum, err := inspect(filepath.Join(base, rel), name, system, arch)
			if err != nil {
				return nil, 0, fmt.Errorf("校验 %s 失败: %w", rel, err)
			}
			fmt.Fprintf(&sums, "%x  %s\n", sum, rel)
			names = append(names, name)
			count++
		}
		if len(names) == 0 || commands != nil && !slices.Equal(names, commands) {
			return nil, 0, fmt.Errorf("%s 命令缺失或与其他平台不一致", folder)
		}
		commands = names
	}
	if count == 0 {
		return nil, 0, fmt.Errorf("未找到可校验的产物")
	}
	return sums.Bytes(), count, nil
}

// 读取 Go 构建信息即可核对异构产物，无需执行目标平台的程序。
func inspect(path, name, system, arch string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if stat.Mode().Perm()&0111 == 0 {
		return nil, fmt.Errorf("产物缺少执行权限")
	}
	info, err := buildinfo.Read(f)
	if err != nil {
		return nil, err
	}
	settings := make(map[string]string)
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	if info.Main.Path == "" || info.Path != info.Main.Path+"/cmd/"+name || settings["GOOS"] != system || settings["GOARCH"] != arch || settings["CGO_ENABLED"] != "0" {
		return nil, fmt.Errorf("命令、平台或 CGO 设置不符，实际为 %s %s/%s CGO_ENABLED=%s", info.Path, settings["GOOS"], settings["GOARCH"], settings["CGO_ENABLED"])
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return nil, err
	}
	return hash.Sum(nil), nil
}
