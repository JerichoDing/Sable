# SQLite 决策 PoC

该目录是独立 Go module，不是生产 TeamService，也不加入根模块依赖。用于 DS-Bot 对齐 T01 的存储决策：验证 `modernc.org/sqlite v1.62.0` 在 Go 1.27.3 下不依赖 CGO，并能支持单写者 + Message/Outbox 事务。

## 运行

```bash
cd scripts/sqlite-poc
CGO_ENABLED=0 go test -v ./...
go test -race ./...
```

所有测试只创建 `t.TempDir()` 数据库，不读取或迁移真实应用数据。

## 已验证（2026-11-11）

macOS arm64 本机 5 项通过，定向 race 通过：

先运行仅测试文件，因缺少 `openStore/enqueue` 编译失败；加入最小实现后转绿。该 PoC 不模拟完整进程被 kill 或文件系统断电，事务回滚/重开测试不能替代 T10 的真实故障恢复测试。

交叉编译，全部 `CGO_ENABLED=0 go test -c` 成功：darwin/arm64、darwin/amd64、linux/amd64、windows/amd64。**Windows/Linux 未运行测试**，只是编译证据。测试二进制约 10–11 MiB，包含测试框架等开销，不代表生产包体净增。

## 决策

- 单连接保证本 PoC 的 connection-local PRAGMA 初始化一致。生产若增加连接池，必须逐连接初始化 foreign_keys/busy_timeout 等，不能只执行一次 PRAGMA 后假设所有连接相同。
- 核心依赖 `modernc.org/sqlite v1.62.0`、`modernc.org/libc v1.80.1` 的 LICENSE 均包含 BSD 三条款。go.mod/go.sum 固定本次解析结果；生产分发时需生成完整传递依赖许可清单并附适用版权声明。这里不构成法律合规结论。

## 交叉编译复现

输出放临时目录，避免把二进制提交到源码仓库：

```bash
out="$(mktemp -d)"
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go test -c -o "$out/sqlite-darwin-arm64.test" .
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go test -c -o "$out/sqlite-darwin-amd64.test" .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$out/sqlite-linux-amd64.test" .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o "$out/sqlite-windows-amd64.test.exe" .
```
