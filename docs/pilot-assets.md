# Pilot 素材迁移

2026-11-11 从本机 `pilot` 项目平移 72 个原始图片文件（其中模型/厂商素材 62 个），来源版本、逐文件路径和 SHA-256 见 `third_party/pilot/assets-manifest.json`；原仓库许可证见同目录 `LICENSE`。图片保持原始字节。

素材目录、来源及 SHA-256见[移植清单](../third_party/pilot/assets-manifest.json)。解析优先级和图像可见性由[资源测试](../internal/assets/assets_test.go)验证。图标保留来源品牌色，交互状态由外层控件承担。

已有鲸鱼助手头像及动效继续承担助手身份；本次补齐品牌与模型图标。原项目主题预览、壁纸、宠物、音效及说明文档截图不属于本次品牌素材迁移范围。
