# 动态鲸鱼公共组件

2026-11-11 用户明确要求按 DS-Bot 动态鲸鱼 1:1 还原。此授权针对鲸鱼组件；应用名称仍是 MyGo Pilot。实现保持原生 MyGo，不引入 DSH、浏览器或 Agent 逻辑。

固定参考：[`8e0013e077eaeccc137327956e18425e73a5bb8c`](https://github.com/Fei2411/DS-Bot/tree/8e0013e077eaeccc137327956e18425e73a5bb8c) 的 `characters.js`、`styles.js:24–103`、`mark.js`、`inks.js`。授权与修改声明见 [third_party/ds-bot](../third_party/ds-bot/NOTICE)。这里对齐的是应用内 BotMark；启动窗口的水池、喷水和跨窗口交接不是这个组件的组成部分。

![原生动效预览](previews/whale-motion.gif)

## 使用

唯一组件入口为 `internal/whale.View`，app/chat 均可复用：

```go
whale.View(c.Key("assistant-avatar"), whale.Options{
    Size: theme.DetailAvatarSize,
    State: whale.Thinking,
    Live: true,
    Gaze: true,
    Pokeable: true,
    Label: "逗逗鲸鱼",
})
```

静态历史消息使用 `whale.Options{Size: theme.AvatarSize}`。布局尺寸来自 theme；轮廓坐标是原始美术数据的例外，不按间距阶梯取整。`c.Key` 决定实例生命周期；`ID` 决定 Lively 下的眨眼相位与四种小动作分配。`Pokeable` 创建原生按钮，不应嵌套在另一个按钮内。

- `Normal`：状态动效、可选抚摸/点击/视线反馈；静止时没有额外眨眼，与源默认值相同。
- `Quiet`：只保留状态动效。
- `Lively`：增加 idle/alert 眨眼、idle 小动作和无限提醒跳动。
- 系统 `ReduceMotion` 或 `Disabled`：所有层保持静态；不创建自驱动刷新。

通用设置中的“角色动效”持久化这三档，默认 `Normal`；保存成功后同步现有和新建 Chat、侧栏、搜索、Bot 管理与形象预览。历史消息和静态形状选项仍不启用持续动效。`Lively` 的空闲角色在关键帧静止区间等待下一次动作，运动区间按 `WhaleFrameInterval` 绘制；多个角色或其他动画同时可见时仍可能频繁绘制。系统减少动态效果优先。切换为安静或系统减少动态效果时会取消正在进行的点击反馈，恢复设置后不重播旧动作。

所有时长、关键帧、缓动类型、抚摸与视线幅度位于 `internal/theme/whale.go`；颜色经 `PaletteFor`。鲸鱼墨色为亮色 `#4d6bfe`、暗色 `#6a84ff`，暗色值与 UI accent 有意不同，来自参考 `inks.js`。

## 状态矩阵

| 状态/输入 | 表现 |
| --- | --- |
| idle/default | 静态；Lively + Live 时眨眼并按 ID 分配 hop/sway/stretch/look |
| thinking | 2.2s 身体思考摆动 + 眯眼 |
| searching | 1s 身体倾斜 + 1.6s 双眼扫描 |
| working | 1.6s 上下摆动 + 2.4s 眨眼 |
| sending | 1.1s 横向冲刺 |
| orbit / waiting | 2.6s 中心摇摆 + 眼睛转动 |
| alert | Normal/Quiet 跳两次；Lively 循环 |
| done / 运行结束转 idle | 1.8s 单次挤压回弹 |
| hover（Live + Pet） | 抚摸倾斜、蹭动、延迟出现的弯眼；离开后恢复 |
| press/click（Pokeable） | 0.8s 跳起转圈；结束回到当前业务状态 |
| focus | 原生按钮焦点环；Enter/Space 同样可触发 |
| selected | 由外层选择控件承担；透明眼睛透出选中背景 |
| disabled / ReduceMotion | 静态且不接受点击动效 |

## 接入

- 聊天标题：随真实 Pi 状态改变；标题按钮行为保留。
- 会话详情、欢迎页：大尺寸视线跟随与点击反馈。
- 等首个内容：思考鲸鱼；历史消息头像静态。
- 公共 Bot identity 头像：映射 running/waiting/failed/offline，外层禁用时停止。
- `chat_whale.go` 只投影已有消息/工具/提问/压缩状态。read/search 等为 searching，写工具为 working，消息工具为 sending；用户确认优先显示 alert。

## 渲染与验证

原始轮廓顶点、腹部和 7% 阴影、两个倾斜胶囊眼睛均保留。眼睛从整个身体绘制结果中扣除，不能用某一种背景色填充。身体百分比位移和旋转中心以 SVG fill-box（`4,20.9,91.9,58.1`）计算，眼组使用独立的 fill-box；缓动在每一段关键帧之间求解 CSS cubic-bezier。

原生矢量栅格器绘制到每实例复用的纹理；身体与眼罩缓冲有固定上界。眼睛变化更新同一纹理，不向 MyGo 的 SVG picture cache 不断添加新对象。刷新走 `Painter.After` 的 paint-only 路径，不重建页面；隐藏/卸载后不再请求绘制。只有明确启用 Gaze 的大头像轮询指针；历史消息不轮询。

![源码浏览器与原生实现对照](previews/whale-source-comparison.png)

上行为 Chrome 执行固定参考 SVG/CSS，下行为原生渲染。统一 100 DIP、亮色、480ms；顺序为 idle/thinking/searching/working/sending/orbit/waiting/alert/done。九种状态的每通道平均绝对像素差为 0.235–0.470 / 255。该证据验证轮廓、遮罩与姿态，**不是跨渲染器逐像素零差声明**；边缘抗锯齿存在差别。GIF 是原生绘制帧，30fps 导出预览；运行时目标为 60fps。

自动检查覆盖源码关键帧、有限动画收尾、点击实例隔离、键盘操作、hover 延迟与恢复、镂空眼睛、固定纹理身份、减少动态效果和 Pi 状态投影。新增 UI 测试运行 `-count=5`；完整验证命令为 `go build ./...`、`go test -p 1 ./internal/...`。`-p 1` 避免并行包测试与长流式帧预算测试争用 CPU。

本轮最终验证：`go build ./...`、`go test -p 1 ./internal/...` 全部通过；`go test ./internal/whale -count=5` 与 `TestWhaleFollowsAgentActivity -count=5` 通过。完整回归包含 50KB 长流式帧预算验收。

## 2026-11-11 独立配色与随机角色

入口：**会话详情 → 会话角色 → 更换角色**；**设置 → 通用 → 角色 → 更换角色** 编辑当前主会话。保留鲸鱼，并提供用户桌面 `grok-bot.png` 中的 13 种扁平角色，按截图五列顺序展示；“使用鲸鱼”独立放在上方，不打乱参考顺序。

![亮色角色选择器](previews/character-picker-light.png)
![暗色角色选择器](previews/character-picker-dark.png)

- 手动选择形状与颜色相互独立；19 种 DS-Bot 墨色预设包含极光渐变，也支持原生自定义颜色选择器。
- 显式角色颜色不改变界面强调色。“跟随强调色”恢复原有继承行为；“使用鲸鱼”只恢复形状，保留当前颜色。
- 外观保存到应用设置的 `sessionCharacters[projectRoot][sessionID]`，每个会话独立；切换、并排显示与历史重开均按各自会话恢复。新会话不继承另一会话的单独修改。旧 `avatarShape`、`avatarColor` 仅保留为未单独配置会话的兼容默认值。
- 用途由用户显式选择：通用、编程、研究、写作、规划；名称、外观与消息内容均不用于猜测用途。用途与外观独立保存，默认通用。
- 用途随下一条 `PromptRequest.rolePurpose` 传入 sidecar，由 Pi `before_agent_start` 扩展应用工作偏向。切回通用清除偏向，不改变消息正文、工具权限或计划模式约束。运行中的回合不因修改用途而重启。
- “随机一个”只在用户点击时产生一次随机选择并保存具体形状/颜色；不在绘制时调用随机数。公共 `whale.RandomLook(seed)` 可按身份稳定生成随机外观。随机池是截图中的 13 种角色，鲸鱼由用户显式选择。

```go
whale.View(c.Key("avatar"), whale.Options{
    Look: whale.Look{Shape: "whale", Color: "green"},
    Size: theme.BotAvatarSize,
    State: whale.Working,
})
// 另一处可复用完全相同的动效与渲染逻辑：
look := whale.RandomLook("stable-bot-id")
```

颜色的单一来源为 `internal/theme/character.go`，由 `PaletteFor` 填充后经 `Palette.CharacterPaint` 解析。预设名保留明暗配色对，自定义 `#rrggbb` 保持字面值；极光沿原始 `(18,10) → (78,92)` 方向绘制三色渐变。

角色几何来自用户提供的截图，已转换为可缩放轮廓和透明胶囊眼睛，见 `internal/whale/reference_shapes.go`（包含原图 SHA-256）。`scripts/generate-avatar-shapes.py` 可用 Pillow/NumPy/SciPy 重新生成；这些工具不是应用运行依赖。源图中小图标分辨率有限，轮廓做了亚像素平滑；没有将所找到的另一版本公开重建应用的八种形状冒充这张图中的十三种形状。

截图不提供逐帧时序。新形状接入现有的 DS-Bot 状态动效、视线、抚摸、点击和减少动态效果；星形/十字/六边形工作时摇摆，方块/双瓣/豆子/蛋形/拱形工作时挤压回弹。这里对齐截图中的视觉与角色选择体验，不宣称验证过 Grok Bot 全状态的原始时序。

![角色形状一览](previews/character-shapes.png)

换色/换形状沿用原有固定纹理，更新内容而不重置状态动画时钟。测试覆盖实际选择器点击、明暗模式、自定义颜色、随机结果稳定性、设置保存失败时保留旧状态、并排/新会话隔离、历史重开、用途选择与清除、所有角色镂空眼睛，以及换形状/渐变时纹理身份保持不变。

2026-11-11 续做验证（全局外观版本）：`go build ./...`、`go test -p 1 ./internal/...`、`git diff --check` 通过；角色选择器（含真实设置弹窗）、公共组件与配色测试通过 `-count=5`。全量回归同时修正了渠道页面已移除副标题的断言，并避免长表单把滚动区标题压缩为零高度。侧栏助手头像也使用同一份已保存的外观。
