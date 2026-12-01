# 发布流程（R-M1.7）

> 当前状态：**无开发者证书的本地构建**。DMG 可构建、本机可运行（ad-hoc 签名）。
> 分发到其他机器需要完成「正式签名与公证」。

## 本地构建（无证书）

```bash
# 1. sidecar（需要 bun）
cd sidecar && bun install && bun run build

# 2. 应用（自动编译 → 打包 Resources（含 sidecar 与 libghostty-vt）
#    → ad-hoc 签名 → DMG）
go tool mygo build
# 产物：build/darwin-arm64/MyGo Pilot.app + mygo-pilot-<ver>-arm64.dmg
```

已验证（2026-11-07）：
- `Resources/pi-sidecar`（执行位保留，bun 编译单二进制，独立可跑）
- `Resources/libghostty-vt.dylib`（terminal 插件）
- .app 启动后主进程自动从 Resources 发现并拉起 sidecar
- `internal/pi.sidecarBinPath` 查找链：`MYGO_PI_SIDECAR` env → app Resources → 可执行文件旁 → 开发仓

## 正式签名与公证（有 Apple Developer 证书后）

1. **证书**：Developer ID Application 证书（分发 .app 外部机器必需）。
2. **mygo.config.ts 签名配置**：查 `mygo build` 的签名参数（`mygo build -h`；
   大概率有 `--sign`/identity 相关 flag 或 mygo.config.ts `macos.signingIdentity`
   字段），把 ad-hoc 换成 Developer ID。
3. **公证**：

   ```bash
   xcrun notarytool submit mygo-pilot-<ver>-arm64.dmg \
     --apple-id <id> --team-id <team> --password <app-specific-password> --wait
   xcrun stapler staple mygo-pilot-<ver>-arm64.dmg
   ```

4. **sidecar 与 dylib 的签名**：嵌入 .app 的辅助二进制随 bundle 整体签名
   （`codesign --deep` 或 mygo build 内建路径）；若分开签，保持 ad-hoc →
   Developer ID 顺序重签 `Resources/pi-sidecar`。
5. **验证**：`spctl -a -vv "MyGo Pilot.app"` 应返回 `accepted, source=Notarized Developer ID`。

## 三平台交叉构建

- `mygo build --platform <target>`（查 `mygo build -h` 的平台 flag）。
- Windows/Linux 产物本机只能构建不能跑；冒烟按 R-M1.2 交接的三平台清单交 QA。
- sidecar 平台差异：bun compile 产物按构建平台；三平台分发需在对应平台
  （或 CI matrix）各构建一次 sidecar 并经 `resources/<platform>-<arch>/`
  目录按平台分发（mygo.config.ts resources 的平台目录机制）。

## 版本与更新

仓库使用本地开发构建配置，版本取自 `mygo.config.ts.version`。自动更新默认关闭。先在 sidecar 目录运行 `bun run build`，再在仓库根目录运行 `go tool mygo build -skip-dmg` 可验证本机应用包。

正式启用更新前，发行负责人需提供实际 HTTPS feed、与发布私钥匹配的公钥，并在受控构建环境中配置私钥。发行验收需覆盖签名、公证、签名清单和从前一版本升级。
