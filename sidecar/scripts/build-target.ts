// MyGo packages the basename of this file next to the application. Keep the
// Linux cross-build separate from the macOS development executable.
function sidecarBuild(target: string | undefined) {
  switch (target) {
    case "windows/amd64":
      return { output: "dist/pi-sidecar.exe", bunTarget: "bun-windows-x64-baseline" };
    case "linux/amd64":
      return { output: "dist/linux-amd64/pi-sidecar", bunTarget: "bun-linux-x64-baseline" };
    default:
      return { output: process.platform === "win32" ? "dist/pi-sidecar.exe" : "dist/pi-sidecar" };
  }
}

export const { output, bunTarget } = sidecarBuild(process.env.SABLE_BUILD_TARGET);
