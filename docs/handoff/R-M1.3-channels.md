
## 2026-11-10 边界与模型来源修订

- 默认数据根统一为 `~/.mygo-pilot`；sidecar 启动时注入 `MYGO_PILOT_ROOT` 与 `PI_CODING_AGENT_DIR=~/.mygo-pilot/agent`，不读取其他应用的 `~/.pilot`、`~/.pi` 或旧历史。
- 主会话不再加载 Pilot 旧会话列表，设置页移除旧会话迁移入口；历史只来自当前 sidecar 的 `~/.mygo-pilot/agent/sessions`。
- `channel.ts` 不再根据 `ANTHROPIC_*` 环境变量自动生成 `pilot-anthropic/glm-5.3`；`listModels` 只返回用户实际配置的 `~/.mygo-pilot/agent/models.json`，无配置返回空列表。
- 渠道页新增真实模型表单：Provider ID/名称、Base URL、API、Model ID/名称、API Key 环境变量名；写入仅保存环境变量名，不保存密钥。
- `setModelsConfig` RPC 新增/更新真实 provider/model；默认模型在列表中不存在时自动清空，不继续展示失效模型。
