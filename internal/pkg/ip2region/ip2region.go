// ip2region 包使用内嵌的 xdb 数据库离线查询 IPv4 和 IPv6 归属地。
package ip2region

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

var (
	//go:embed data/ip2region_v4.xdb
	ipv4 []byte
	//go:embed data/ip2region_v6.xdb
	ipv6 []byte

	ErrInvalidIP = errors.New("ip2region: 无效的 IP 地址")
	ErrNotFound  = errors.New("ip2region: 未找到归属地")
)

// Region 对应官方数据的五个字段。未知值用空字符串表示。
type Region struct {
	Country     string `json:"country"`
	Province    string `json:"province"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	CountryCode string `json:"country_code"`
}

// Lookup 返回结构化归属地，可并发调用。无效地址和未命中分别返回 ErrInvalidIP 和 ErrNotFound。
func Lookup(ip string) (Region, error) {
	raw, err := Search(ip)
	if err != nil {
		return Region{}, err
	}
	return parseRegion(raw)
}

// Search 返回 xdb 原始记录，保留分隔符和占位值。IPv4 映射地址使用 IPv4 数据库。
func Search(ip string) (string, error) {
	addr, err := xdb.ParseIP(strings.TrimSpace(ip))
	if err != nil {
		return "", ErrInvalidIP
	}
	version, data := xdb.IPv6, ipv6
	if len(addr) == xdb.IPv4.Bytes {
		version, data = xdb.IPv4, ipv4
	}

	// 上游 Search 会写入查询器的 IO 计数。每次独立创建查询器，只共享只读数据，不复制数据库。
	searcher, err := xdb.NewWithBuffer(version, data)
	if err != nil {
		return "", fmt.Errorf("ip2region: 加载 %s 数据库: %w", version.Name, err)
	}
	raw, err := searcher.Search(addr)
	if err != nil {
		return "", fmt.Errorf("ip2region: 查询 %s 归属地: %w", version.Name, err)
	}
	if raw == "" {
		return "", ErrNotFound
	}
	return raw, nil
}

func parseRegion(raw string) (Region, error) {
	fields := strings.Split(raw, "|")
	if len(fields) != 5 {
		return Region{}, fmt.Errorf("ip2region: 归属地应有 5 个字段，实际为 %d 个", len(fields))
	}
	for i, field := range fields {
		if field == "0" {
			fields[i] = ""
		}
	}
	return Region{
		Country:     fields[0],
		Province:    fields[1],
		City:        fields[2],
		ISP:         fields[3],
		CountryCode: fields[4],
	}, nil
}
