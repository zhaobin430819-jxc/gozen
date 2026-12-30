package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

// 只响应测试中登记的地址，确保整个流程可以离线验证。
type responses map[string][]byte

func (r responses) RoundTrip(req *http.Request) (*http.Response, error) {
	b, ok := r[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("未预期的地址 %s", req.URL)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func read(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUpdate(t *testing.T) {
	dir := t.TempDir()
	ref := strings.Repeat("a", 40)
	v4, v6 := "ip2region_v4.xdb", "ip2region_v6.xdb"
	files := []string{v4, v6, "SHA256SUMS"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("旧数据"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	url := raw + "/" + ref + "/data/"
	replies := responses{api + "/commits?path=data&per_page=1": []byte(`[{"sha":"` + ref + `"}]`)}
	var entries []string
	var sums strings.Builder
	for _, name := range []string{v4, v6} {
		b := read(t, filepath.Join("../..", dataDir), name)
		h := sha1.New()
		fmt.Fprintf(h, "blob %d\x00", len(b))
		h.Write(b)
		entries = append(entries, fmt.Sprintf(`{"name":%q,"size":%d,"sha":"%x"}`, name, len(b), h.Sum(nil)))
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), name)
		replies[url+name] = b
	}
	replies[api+"/contents/data?ref="+ref] = []byte("[" + strings.Join(entries, ",") + "]")
	client := &http.Client{Transport: replies}

	checkFailure := func(want string) {
		t.Helper()
		if err := update(client, dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("期望错误包含 %q，得到 %v", want, err)
		}
		for _, name := range files {
			if string(read(t, dir, name)) != "旧数据" {
				t.Fatalf("更新失败时覆盖了 %s", name)
			}
		}
	}
	// 先模拟第二份文件下载失败，再保持长度不变破坏内容，验证两种失败都保留旧库。
	data := replies[url+v6]
	delete(replies, url+v6)
	checkFailure("下载 " + v6 + " 失败")
	replies[url+v6] = data
	replies[url+v6][0] ^= 1
	checkFailure("Git 对象 ID")
	replies[url+v6][0] ^= 1
	if err := update(client, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{v4, v6} {
		if !bytes.Equal(read(t, dir, name), replies[url+name]) {
			t.Fatalf("%s 未正确更新", name)
		}
	}
	manifest := string(read(t, dir, "SHA256SUMS"))
	if !strings.Contains(manifest, ref) || !strings.HasSuffix(manifest, sums.String()) {
		t.Fatalf("来源或校验值错误，得到 %s", manifest)
	}
	if err := verify(filepath.Join(dir, v4), xdb.IPv6, "::1"); err == nil {
		t.Fatal("应拒绝使用 IPv4 库作为 IPv6 库")
	}
}

func TestInstallRollback(t *testing.T) {
	dir, stage := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "v4"), []byte("旧数据"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "v4"), []byte("新数据"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := install(dir, stage, []string{"v4", "v6"}); err == nil {
		t.Fatal("缺少第二份文件时应更新失败")
	}
	if string(read(t, dir, "v4")) != "旧数据" {
		t.Fatal("替换失败后未恢复第一份文件")
	}
}
