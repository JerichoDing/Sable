# Sable 官网

纯静态站点：`index.html` + `styles.css` + `main.js` + `assets/`，无依赖、无构建步骤。

## 本地预览

```bash
cd website && python3 -m http.server 4321   # 打开 http://localhost:4321
```

直接双击 `index.html` 也能打开。

## 素材更新与发布

应用的品牌素材更新后，从 `resources/icon.png` 与 `internal/assets/brand/vortex_*` 重新导出至站点的 assets 目录。渠道图标取自 `internal/assets/bots/`。静态托管使用本目录作为发布目录，构建命令留空。
