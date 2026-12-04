# 发布流程（R-M1.7）

> 当前状态：**无开发者证书的本地构建**。DMG 可构建、本机可运行（ad-hoc 签名）。
> 分发到其他机器需要完成「正式签名与公证」。

## 本地构建（无证书）

在仓库根目录运行 `scripts/build.sh`。各目标的资源位置和 sidecar 构建参数见[打包入口](../scripts/build.sh)。

独立验收 macOS 原生窗口时，先运行 `scripts/close-test-windows.sh`，再启动测试包。隔离包标识使用 `tech.bestfulfill.sable.qa.*`，以便清理脚本找到上一轮窗口。

## 正式签名与公证（有 Apple Developer 证书后）

发行负责人在受控构建环境用 Developer ID 签名应用及内嵌二进制，将 DMG 交付 Apple 公证，装订回执并用 Gatekeeper 验证实际发布包。Windows 与 Linux 的产物在对应平台完成冒烟。

## 版本与更新

本地应用包验证可运行 `scripts/build.sh -skip-dmg`。

正式启用更新前，发行负责人需提供实际 HTTPS feed、与发布私钥匹配的公钥，并在受控构建环境中配置私钥。发行验收需覆盖签名、公证、签名清单和从前一版本升级。
