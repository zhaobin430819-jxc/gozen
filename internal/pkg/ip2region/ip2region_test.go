package ip2region

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

func TestDatabases(t *testing.T) {
	for _, path := range []string{"data/ip2region_v4.xdb", "data/ip2region_v6.xdb"} {
		if err := xdb.VerifyFromFile(path); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := os.ReadFile("data/SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	_, sums, _ := strings.Cut(string(manifest), "\n")
	got := fmt.Sprintf("%x  ip2region_v4.xdb\n%x  ip2region_v6.xdb\n", sha256.Sum256(ipv4), sha256.Sum256(ipv6))
	if got != sums {
		t.Fatalf("内嵌数据库与 SHA256SUMS 不一致，实际为\n%s", got)
	}
}

func TestLookup(t *testing.T) {
	got, err := Lookup("113.92.157.29")
	if err != nil || got.Country == "" {
		t.Fatalf("IPv4 查询得到 %+v，错误 %v", got, err)
	}
	if mapped, err := Lookup(" ::ffff:113.92.157.29 "); err != nil || mapped != got {
		t.Fatalf("IPv4 映射地址查询得到 %+v，错误 %v", mapped, err)
	}
	raw, err := Search("1.2.3.4")
	if err != nil || strings.Count(raw, "|") != 4 {
		t.Fatalf("原始记录为 %q，错误 %v", raw, err)
	}
}

// 解析规则使用固定样本，避免上游调整地址归属后需要修改测试。
func TestParseRegion(t *testing.T) {
	want := Region{Country: "中国", Province: "广东省", City: "深圳市", ISP: "电信", CountryCode: "CN"}
	got, err := parseRegion("中国|广东省|深圳市|电信|CN")
	if err != nil || got != want {
		t.Fatalf("解析得到 %+v，错误 %v", got, err)
	}
	got, err = parseRegion("Australia|Queensland|Brisbane|0|AU")
	if err != nil || got.ISP != "" || got.CountryCode != "AU" {
		t.Fatalf("占位值处理错误，得到 %+v，错误 %v", got, err)
	}
}

func TestLookupErrors(t *testing.T) {
	for _, ip := range []string{"", " ", "256.0.0.1", "2001:::1", "1.2.3.4:80", "1.2.3.4, 8.8.8.8"} {
		if got, err := Lookup(ip); !errors.Is(err, ErrInvalidIP) || got != (Region{}) {
			t.Errorf("无效地址 %q 得到 %+v，错误 %v", ip, got, err)
		}
	}
	// 保留文件头并清空索引，稳定复现数据库未命中的情况。
	original := ipv6
	t.Cleanup(func() { ipv6 = original })
	ipv6 = make([]byte, xdb.XdbBufferMinBytes+1)
	copy(ipv6, original[:xdb.HeaderInfoLength])
	if _, err := Lookup("::1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("未命中应返回 ErrNotFound，得到 %v", err)
	}
	for _, raw := range []string{"中国|广东省", "中国|广东省|深圳市|电信|CN|多余字段"} {
		if _, err := parseRegion(raw); err == nil {
			t.Errorf("应拒绝字段数不符的记录 %q", raw)
		}
	}
}

func TestConcurrentLookup(t *testing.T) {
	var wg sync.WaitGroup
	for _, ip := range []string{"223.5.5.5", "2400:3200::1"} {
		want, err := Lookup(ip)
		if err != nil || want.Country == "" {
			t.Fatalf("查询 %s 得到 %+v，错误 %v", ip, want, err)
		}
		for range 16 {
			wg.Go(func() {
				got, err := Lookup(ip)
				if err != nil || got != want {
					t.Errorf("并发查询 %s 得到 %+v，错误 %v", ip, got, err)
				}
			})
		}
	}
	wg.Wait()
}
