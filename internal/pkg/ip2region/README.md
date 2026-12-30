# 离线查询 IP 归属地

在项目内导入 `<go.mod 中的模块路径>/internal/pkg/ip2region`。两个查询函数均可并发使用，无需初始化、联网、指定文件路径或关闭资源。

```go
region, err := ip2region.Lookup("113.92.157.29")
if err != nil {
    return err
}
fmt.Println(region.Country, region.Province, region.City, region.ISP, region.CountryCode)
// 中国 广东省 深圳市 电信 CN
```

- `Lookup` 返回国家、省份、城市、运营商和两位国家代码。库中的占位值 `0` 转为空字符串，`Reserved` 等原始标记保留。
- `Search` 返回原始记录，如 `中国|广东省|深圳市|电信|CN`。
- 两个函数都接收单个 IP 字符串，自动去掉首尾空白。IPv4 映射地址走 IPv4 库。端口、网段和多个地址组成的列表均无效。
- 用 `errors.Is(err, ip2region.ErrInvalidIP)` 识别无效输入，用 `errors.Is(err, ip2region.ErrNotFound)` 识别合法地址未命中。内网地址可能命中保留地址记录。

## 数据来源与更新

在项目根目录执行以下命令，更新 [ip2region 官方数据](https://github.com/lionsoul2014/ip2region/tree/master/data)。

```sh
make update-ip2region
```

命令通过 GitHub API 获取默认分支上最近一次修改 `data` 的提交，从该提交下载 IPv4 和 IPv6 数据。每份文件都要与官方清单中的大小和 Git 对象 ID 一致，并通过 xdb 格式、IP 版本及五字段试查。下载或校验失败会保留原文件。

成功后，两个 xdb 和记录来源提交、文件摘要的 [SHA256SUMS](data/SHA256SUMS) 一起更新。请将这三个文件一并纳入版本控制。可在项目根目录用 `go test -count=1 ./internal/pkg/ip2region` 离线复核。数据随附[上游许可证](data/LICENSE.md)。

**更新后需重新构建**使用归属地查询的程序。两份数据在编译时嵌入，合计约 46.2 MiB。框架仓库还需执行 `make build-cli`，让后续创建的项目带上新数据。已有独立项目在各自根目录运行同一更新命令。
