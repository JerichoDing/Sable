// 构建脚本：bun build --compile 单二进制 + 编译期注入 Pi SDK 版本
// + macOS ad-hoc 签名（本机直接运行 bun 编译产物需要签名，否则被
// Gatekeeper SIGKILL）。
//
// 注意：不用 Bun.build() API——它在 compile:true 下忽略 outfile 的
// 文件名（产物名取 entrypoint basename），已实测踩坑；CLI 版正常。
import { $ } from "bun";
import { bunTarget, output } from "./scripts/build-target.ts";
import { publishBinary } from "./scripts/publish-binary";

const sdk = await Bun.file(
  "node_modules/@earendil-works/pi-coding-agent/package.json",
).json();
const sdkVersion = sdk.version ?? "unknown";

const flags = bunTarget ? [`--target=${bunTarget}`] : [];

await publishBinary(output, async (candidate) => {
  await $`bun build src/main.ts src/runtime/codemode-worker.ts --compile ${flags} --outfile ${candidate} --define PI_SDK_VERSION=${JSON.stringify(sdkVersion)}`;
  if (!bunTarget && process.platform === "darwin") {
    await $`codesign -f -s - ${candidate}`.quiet();
    await $`codesign --verify --strict ${candidate}`.quiet();
  }
});
console.log(`built ${output} (pi-sdk ${sdkVersion})`);
