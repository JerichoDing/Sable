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

1. WAL 与 foreign_keys 实际开启，孤立 outbox 被拒绝。
2. message 写入与 outbox 写入之间注入错误，整个事务回滚。
3. 重复 client request/recipient 去重，包括客户端重试时生成了不同 message ID。
4. 关闭/重开数据库后已提交消息及队列保留。
5. 24 个并发生产者通过单连接写入，消息/队列数量一致。

先运行仅测试文件，因缺少 `openStore/enqueue` 编译失败；加入最小实现后转绿。该 PoC 不模拟完整进程被 kill 或文件系统断电，事务回滚/重开测试不能替代 T10 的真实故障恢复测试。

交叉编译，全部 `CGO_ENABLED=0 go test -c` 成功：darwin/arm64、darwin/amd64、linux/amd64、windows/amd64。**Windows/Linux 未运行测试**，只是编译证据。测试二进制约 10–11 MiB，包含测试框架等开销，不代表生产包体净增。

## 决策

- 推荐 T07 采用此固定 driver 版本建立 Go 独占写入的 TeamStore。
- 根应用依赖暂不修改；T07 冻结 schema/migration/backup 后再接入。
- 本样例只有 messages/outbox 两表，不是生产 schema。多 workspace 键、payload/revision、ACL、审计、取消、未知终态对账仍按主计划实现。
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

## W2 schema 候选（2026-11-12）

新增 `team-schema.sql` 和 `team_schema_test.go`，设计与接入顺序见 `../../docs/team-runtime-design.md`。仍是独立模块，仅测试临时数据库；生产应用未引入此 schema。运行 `go test ./...` 和 `go test -race ./...`。覆盖事务迁移、版本保护、跨团队/上下文约束、最后 Main、并发 Run、重开去重、备份与损坏保护；不把关闭/重开当成实进程崩溃测试。
