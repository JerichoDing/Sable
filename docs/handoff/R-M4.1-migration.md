# R-M4.1 交接文档：旧数据迁移工具

> 交接对象：R-M4.2（自动更新）负责人
> 完成时间：2026-11-07 · 验收状态：**通过**（全链路：导入→列表→恢复回放）

## 验收结果

| 验收项 | 结果 |
|---|---|
| 读旧格式 | ✅ `internal/sessions`（R-M1.5 读侧直接复用，补 `New()` 构造） |
| 权威写 | ✅ sidecar `importSession` RPC：`SessionManager.create + appendMessage`（SDK API 落盘，零格式漂移；thinking 块入 content） |
| 迁移器 | ✅ `internal/migration.MigrateAll`（逐会话导入；空会话跳过、失败汇总） |
| UI | ✅ 设置页「迁移 Pilot 旧会话」：说明 + 执行 + 结果汇总（导入/跳过/失败计数） |
| 端到端 | ✅ `e2e-migrate.ts`：临时 HOME 旧数据 → 导入 → **listSessions 可见（首消息预览）→ createSession 恢复 → 历史回放完整** |

## 实现内容

- 协议（向后兼容扩展）：`importSession` RPC + `ImportMessage{role,text,thinking,ts}`，双侧同步。
- `internal/migration`：`MigrateAll` + `Importer` 接口（pi.Client 满足）；单测覆盖（含空会话/消息字段断言）。
- `chat.PIImporter()` 面（与渠道/Skills 同模式）；原数据不动（导入副本语义）。

## 给 R-M4.2 的指引（自动更新）

1. **keygen**：`go tool mygo keygen`（框架自带）产出签名密钥对——先跑通。
2. **配置**：mygo.json `Updates` 字段（查 `cmd/mygo/config.go` 的 Updates 结构：更新 feed URL + 公钥）。
3. **客户端**：`mygo.Updater`（查框架 API：检查更新/下载/安装/重启——`App.Relaunch` 已有）。
4. **发布端**：更新 feed 托管（静态 JSON/最新版本端点）——本仓库无私有服务器，文档化（release.md 增补「更新流」节：feed 格式、上传步骤、灰度策略）。
5. **验收口径**（本地可做）：keygen 产出密钥、构建带 Updates 配置、Updater 初始化不报错；真实「旧版→新版」升级验证需要两版构建 + feed——做到双版本本地 feed 演示（http.server 托管 feed + 旧版检查到新版）。
6. 完成后：执行计划 §9 更新 R-M4 状态；**本会话 R-M4 批次（4.1+4.2）收官**。

## 遗留

- 迁移无逐会话进度（整体汇总）；大会话量时 UI 加进度条。
- 旧会话的模型/时间线元数据不迁移（只迁消息流——列表排序用导入时刻）。
- 重复迁移会重复导入（无去重——按「旧会话标题已在列表」判断可后置）。
