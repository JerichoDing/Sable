# 会话模型选择器

左上角模型图标以及会话详情中的模型行打开同一个选择器。触发器显示下一轮选择，回复详情记录本轮实际使用的模型。可以搜索渠道、模型名称或完整 ID。选择仅影响当前会话。接受发送后按模型完整 ID 更新最近使用，最多十项。收藏、隐藏分别保存于本地设置。

**思考强度和服务速度作用于当前会话的下一回合。** 选择器按 sidecar 返回的实际模型能力绘制。发送、重发和队列启动均携带当时的设置。普通会话的思考强度交由 Pi AgentSession 保存到会话分支。可发送的 Bot 私聊仅显示回合选项，模型身份由 Host 配置；Host 将用户选项随运行请求持久化并传给 SDK。该私聊收到后台团队协作消息时使用原有执行设置。速度在该会话内沿用，新会话从标准档开始。会话工具中的「效率模式」只改变新会话的提示词。

| 状态 | 交互与反馈 |
|---|---|
| 收起、悬停、按下、焦点 | 模型图标有说明和键盘焦点，按下后显示菜单。详情入口同时显示渠道。 |
| 展开、搜索、无匹配 | 搜索框获焦。上下键定位完整模型 ID，Enter 选择，Escape 关闭并归还焦点。中文输入法组合期间 Escape 留给编辑器。 |
| 当前回合选项 | 分段控件显示已选档，可点击或用键盘选择。切换时保留草稿。分组标题标记实际会话的渠道与模型。360 DIP 宽窗口的弹层为 352 DIP，左右各留 4 DIP。 |
| 固定、未知、加载中 | 少于两个有效值的维度隐藏。首次绑定完成前等待 sidecar 返回能力。模型清单另有加载、错误、重试与无配置状态。 |
| 运行中、压缩、只读、团队 | 运行期间可浏览和选择下一轮模型，当前请求保留接受时的模型与配置。重新连接时显示状态。压缩、只读历史、群聊和自动化任务禁用模型入口。私聊的运行状态尚待确认时，参数控件禁用。 |
| 恢复、换模型 | 从持久化历史继续时读取 SDK 保存的模型和思考强度。同模型名的不同渠道使用各自的能力；切换绑定后清除原服务速度。 |
| 当前模型已移除或鉴权失败 | 保留完整身份及已知显示名，输入框说明重选或更新配置。失败凭据仅在对应服务商配置更新后可再试。 |
| 收藏、最近、服务商、隐藏 | 搜索与分类共同决定匹配数及隐藏计数。星标与隐藏操作保留当前选择，展开隐藏项后仍可选用有效模型。 |

## 模型能力

思考档来自 Pi SDK 1.6.0 的 `getSupportedThinkingLevels` 与模型的 `thinkingLevelMap`。例如官方 Responses 的 `gpt-5-pro` 固定为 `high`，隐藏选择控件；Codex `gpt-6.2-astra` 支持低、中、高、极高和最高，SDK 的 `minimal` 映射为 `low`。有明确布尔思考格式的兼容渠道可显示关闭、开启。自定义 Completions 渠道需声明兼容能力或受支持的思考格式。纯文本或视觉输入能力单独判定。

| 端点与协议 | 服务速度 |
|---|---|
| OpenAI 官方 `/v1`，`openai-responses` | 对照逐模型官方清单提供标准 `default`、优先 `priority`、弹性 `flex`。例如 GPT-5.4 有三档，GPT-6.2 Astra 有标准与优先，GPT-5.4 Nano 有标准与弹性。优先通常用量较高，弹性可能变慢或因容量不足而失败。 |
| ChatGPT 官方 `/backend-api`，`openai-codex-responses` | GPT-5.6 Sol、Terra、Luna，GPT-6 Astra、Sol、Luna，GPT-6.1 Sol、Terra，GPT-6.2 Astra、Sol 提供标准和优先。 |
| 自定义代理、其他协议、未核实的模型 | 隐藏速度选择。SDK 端点、协议、模型 ID 三者共同决定能力。Ultrafast 需要另外确认资格及计费，本版本没有提供。 |

速度使用实际提供方请求的 `service_tier`，供应商容量和账户资格会影响实际处理。官方模型目录和产品说明见 [OpenAI 优先处理表](https://openai.com/api-priority-processing/)、[OpenAI API 定价](https://developers.openai.com/api/docs/pricing) 和 [Codex 速度](https://developers.openai.com/codex/speed)。

## 对照与验证

本机 macOS Orca 1.4.278 的发布资源 `shared/native-chat/input/session-options/native-chat-session-speed-tiers.js` 按模型描述生成速度选项。`shared/agent-session/options/codex-message-compiler.js` 分别编译 `effort` 和 `serviceTier`，再按模型可用档位校正。`catalog-providers/agent-session-option-catalog-claude-codex.js` 中 Codex 写入 `service_tier`，Claude 使用自己的 `fastMode`。这些证据来自静态资源。

`internal/chat/chat_model_selector_test.go` 覆盖实际点击、键盘、禁用和模型切换。`TestPiSDKChatUI` 用编译后的 sidecar 将菜单中选择的高强度送到本地 HTTP 模型，断言 `reasoning_effort=high`，随后从新进程恢复同一模型及思考强度。`TestTeamPrivateModelOptionsReachHost` 校验私聊菜单、Host 持久化及传输；`TestHostRealSDKBotConfigurationChangesBeforeNextRun` 校验回环模型实际收到两次私聊的高、低强度。`sidecar/src/runtime/model-controls.sdk.test.ts` 使用真实 Pi 会话和两个 Responses 适配器，在测试 HTTP 传输边界读取请求体，包括 Codex 的 zstd 解压、逐回合调整、切回标准和不支持档位的拒绝。测试未访问付费推理服务。
