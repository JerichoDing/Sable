# Sable 官网

纯静态站点：`index.html` + `styles.css` + `main.js` + `assets/`，无依赖、无构建步骤。

## 本地预览

```bash
cd website && python3 -m http.server 4321   # 打开 http://localhost:4321
```

直接双击 `index.html` 也能打开。

## 设计来源

- 颜色 token 对齐应用的 `docs/design-tokens.md`（Beautiful UI 调色板，主色 `#e4464e`、次色 `#c74579`），明暗双主题 + 跟随系统，选择存在 `localStorage['sable-theme']`。
- 品牌图片来自 `resources/icon.png` 与 `internal/assets/brand/vortex_*`，渠道图标来自 `internal/assets/bots/`。应用的品牌资源更新后，需要重新导出到 `assets/`。
- 首屏窗口模拟的是真实的 Sable 主界面（侧栏、图标轨、工具调用、Changes 卡片），可以交互：收起侧栏、输入消息、重播演示。

## 迁移到 Sable 仓库

把整个目录复制到新仓库（例如 `website/` 或 `docs/`）即可，所有路径都是相对路径。部署到 GitHub Pages / Cloudflare Pages / Vercel 时，发布目录选这个文件夹，构建命令留空。

上线前要确认的链接：
- 下载按钮 → `https://github.com/JerichoDing/Sable/releases`
- 源码 → `https://github.com/JerichoDing/Sable`
