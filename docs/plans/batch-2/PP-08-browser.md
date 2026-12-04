# PP-08 内嵌浏览器产品化 执行计划

① `internal/cdp` 补语义操作面（navigate/text/screenshot/click/fill/extract 最小集）+ 多 tab 管理；② sidecar Agent 工具 `browser_*`（同一受控浏览器实例）；③ 用户可见窗口与 Agent 操作共享页面（打开同一 tab 即可看）。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-08-browser.md)。现行实现可从[相关源码或测试](../../../sidecar/src/runtime/browser-tools.test.ts)追溯。

## 原定验收条件

1. 浏览器页签：输 URL 打开（用户可见窗口）；tab 列表（标题/URL）切换/关闭；
2. 提取按钮 → 当前 tab body 文本入面板（可复制）；截图按钮 → PNG 落盘 + 面板显示路径；
3. `internal/cdp` 测试（headless）：navigate/extract/screenshot/tab 增删切换 全绿（Chrome 缺失 skip 纪律沿用）；
4. UI 测试：页签渲染、tab 行 a11y 标签、地址栏输入+打开（fake browser 注入——App 持 *cdp.Browser 改接口）。
