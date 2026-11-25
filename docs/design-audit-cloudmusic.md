# mygo-cloudmusic 设计审计（证据存档）

> 本文是 MyGo Pilot 设计 token 的证据底稿：对 mygo-cloudmusic 源码的静态审计（未运行、未构建、未截图）。
> 结论已沉淀进 [design-tokens.md](design-tokens.md) 与 [`internal/theme/tokens.go`](../internal/theme/tokens.go)；本文仅作数值溯源与重审参照，后续以那两处为准。

# mygo-cloudmusic 设计规范审计（源码静态分析）

> 方法：只读查看用户本地工作区（含未提交的 PROJECT.md），未运行、未构建、未截图。所有结论都来自源码，**没有在运行界面上实际验证过**。

## 1. 视觉结论
- **桌面 App**（Go + egoist/mygo 原生 UI，按帧重绘）：偏 Apple/macOS 风格的克制中性灰界面，只有一个强调色（OKLCH 红），用低透明度黑/白做悬停和按下状态，大量使用胶囊形（999）和 8–16 圆角。
- **官网**（Solid + CSS）：在同一套中性色和强调色基础上，加入暖色纸张底色（#fbf7f1）、衬线标题（Noto Serif SC）、更大的圆角（22px）、暖色阴影和弹性缓动，更有展示性和编辑排版感。官网另有一套 `--app-*` 变量，专门复刻 App 的配色，用于产品窗口示意。
- 两端强调色**数值一致**：浅色 `oklch(0.6 0.21 24)`，深色 `oklch(0.66 0.2 22)`（深色模式下提亮）。这是跨端共享 token 的明确事实。

## 2. Token 表（已有事实）
| 语义 | App 浅色 / 深色（internal/app/ui_kit.go） | 官网（website/src/styles.css） |
|---|---|---|
| 背景 bg | #ffffff / #141416（paletteFor L29–61） | --app-bg L19 同值；营销页 --paper #fbf7f1/#141214 L4 |
| 侧栏 sidebar | #f4f4f6 / #1c1c1f | --app-side L20 |
| 主文字 text | #1d1d1f / #f5f5f7 | --ink L7 |
| 次级文字 muted | rgba(60,60,67,.62) / rgba(235,235,245,.56) | --ink-2 .66/.62 L8 |
| 弱化文字 faint | .32 / .30 | --ink-3 .36/.32 L9 |
| 分隔线 hairline | 黑 .07 / 白 .07 | --line .08 L10；--app-line .07 L21 |
| 悬停 hover | 黑 .04 / 白 .06 | --hover L11 同值 |
| 按下 press | 黑 .08 / 白 .10 | —（官网未定义） |
| 强调色 accent | oklch(.6 .21 24) / oklch(.66 .2 22) | --accent L12；--accent-soft 10%/16% L13 |
| 强调色上的文字 onAccent | #fff | — |
| 阴影 | cardShade 黑 .16 / .45 | --shadow rgb(80 50 20/.14) / 黑 .5 L14 |
| 字体 | 系统字体（mygo） | --sans 苹方/系统 L25；--serif L24；--mono L27 |
| 缓动 | ui.Snappy；颜色过渡 120ms | --ease (.22,1,.36,1) L28；--spring (.34,1.56,.64,1) L29 |

App 中的使用频次（统计 `internal/app/ui_*.go`，属于归纳，**项目里并没有统一的 scale 定义**）：
- 字号：13（37 次）、12（33）、12.5（24）、14（21）、11.5（12）、30（9）、13.5、10.5、15、17、24。半像素字号很多，说明是按需取值，而不是按一套字号阶梯。
- 圆角：999（15）、12（15）、10（10）、8、14（各 7）、16、24、18、9、3。
- 动效时长：120ms（10，悬停颜色）、600ms（8）、另有 420–800ms 的若干零散值。
- 官网断点：900px / 560px / 600px（L948, L978, L1114, L1119, L1330, L1338）。560 和 600 并存，属于不一致。内容最大宽度 1160px 出现多次（L229, L272, L1012…）。

## 3. 组件矩阵
| 组件 | 来源 | 尺寸/形状 | 状态 |
|---|---|---|---|
| roundButton 图标圆按钮 | ui_kit.go L101–115 | size+16，圆角 999 | 悬停：灰 .14 底，120ms；按下：scale .88（Snappy）；有 Label |
| pillButton 胶囊按钮 | ui_kit.go L117–137 | 高 36，左右内边距 18，间距 8，圆角 999，14/600 文字 | 悬停：底色混入 12% 白色；按下：scale .96 |
| playPause 播放/暂停 | ui_kit.go L80–99 | 两个图标交叉缩放（0.4→1）并淡入淡出 | 播放 / 暂停 |
| segmented 分段控件（App） | ui_kit.go L287–330 | 高 24，内边距 2，圆角 6，13px | 选中项为浮起的胶囊块，带两层阴影（.2 / .06） |
| segmented 主题切换（官网） | theme.tsx L34–59；styles.css ~L181–210 | 9/7px 圆角 | role=radiogroup/radio，aria-checked，.on；跟随系统 + 防首屏闪烁脚本 L10 |
| cover 封面 | ui_kit.go L139–155 | 可传入圆角；未加载时显示占位音符图标 | 图片淡入（artIn） |
| 分页加载 pageFoot | ui_kit.go L342–355 | 12.5px muted 文字 | 加载中 / 出错 |
| 官网 .btn / .feature / .build | styles.css L143–172, L1034–1045, L1221–1247 | 胶囊 / 22px 卡片 / 12px | 悬停时加深阴影、位移，弹性缓动 |
| 进度条（官网示意） | styles.css ~L857–882 | 4px 轨道，圆形拖柄 | 悬停或 focus-visible 时显示拖柄 |

## 4. 可访问性与动效声明
- 官网：`:focus-visible` 使用 2px 强调色描边，偏移 2px（L70–74）；`prefers-reduced-motion` 时全局把动画时长压到接近 0（L1363–1371）；主题控件 ARIA 完整；循环动画默认 `paused`（L360, L632）。
- App：按钮使用 `.Label()` 提供无障碍标签；存在 `FocusRing(false)`（ui_main.go L230），需要确认替代的焦点指示是什么。**App 中未见减少动效的开关**（只是静态搜索没有搜到，不代表一定没有）。
- 对比度：faint（约 .3 透明度）作为文字时，大概率低于 WCAG AA 4.5:1。这是推断，未实测。

## 5. 经验
**值得复用**
1. 把语义 token 拆成：表面层（bg / sidebar / raised）、三级文字（text / muted / faint）、交互叠加层（hover / press），用中性色加透明度表达，深浅色模式各用一份。
2. 强调色使用 OKLCH，深色模式适度提亮 L（.60→.66）、稍降 C。
3. 全站只用一个强调色，另配 soft 版本（10–16% 透明度）作为选中底色。
4. 交互反馈统一为：悬停时颜色过渡约 120ms，按下时缩放（大按钮约 .96，小图标约 .88）。
5. CSS `light-dark()` 配合 `data-theme` 覆盖，再加 head 内联脚本，避免主题闪烁。
6. 官网通过 `--app-*` 变量和产品 token 保持一致，营销层再叠加品牌化的纸张底色和衬线字体：同一套核心 token，两种表达。

**不建议照搬**
- 半像素字号、10 个以上的圆角值、零散的动效时长：都是一次性取值，不是规范。
- 断点 560 / 600 并存。
- App 端 token 只写在 Go 代码里，官网单独复制一份，没有单一来源，容易漂移。
- faint 作为正文颜色时对比度不足；`FocusRing(false)` 时需要提供替代的焦点指示。

## 6. 建议（非现状）
- 收敛字号阶梯，例如 11 / 12 / 13 / 14 / 17 / 24 / 30。
- 收敛圆角：6 / 8 / 12 / 16 / 22 / 999。
- 动效 token：fast 120、base 240、slow 600。
- 把 token 抽成 JSON，同时生成 Go 和 CSS 两端代码。

## 7. 局限
未运行 App 或官网，没有视觉截图对比；`ui_stage_styles.go`、`backdrop.go` 等动效和背景细节只做了扫描，没有逐行审阅；官网 CSS 行号以 grep 结果为准，部分是区段近似值（标为 ~）；App 中 bg 等值对应的精确行号是 `paletteFor` 的 L29–61。
