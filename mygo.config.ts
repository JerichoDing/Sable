import { output as sidecarOutput } from "./sidecar/scripts/build-target.ts";

// MyGo evaluates this for each command. Keep the test and development URL
// schemes separate so opening a local link never selects another environment.
export default ({ command }: { command: string }) => {
  const test = process.env.SABLE_BUILD_ENV === "test";
  const dev = command === "dev";
  return {
    name: test ? "Sable Test" : "Sable",
    identifier: test ? "tech.bestfulfill.sable.test" : "tech.bestfulfill.sable",
    slug: test ? "sable-test" : "sable",
    version: "0.1.0",
    out: "build",
    macos: { minimumSystemVersion: "13.0" },
    linux: { comment: "Sable Agent 桌面客户端（MyGo 原生 UI）", categories: ["Utility", "Development"], webview: false },
    resources: [`sidecar/${sidecarOutput}`],
    icon: "resources/icon.png",
    urlSchemes: [test ? "sable-test" : dev ? "sable-dev" : "sable"],
  };
};
