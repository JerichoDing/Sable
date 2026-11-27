// Run with bun from any directory. TSV columns are kind, importer, dependency.
import { execFileSync } from "node:child_process";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const sidecar = fileURLToPath(new URL("../", import.meta.url));
const repo = dirname(resolve(sidecar));
const rows = new Set<string>();
function edge(kind: string, source: string, target: string) {
  rows.add([kind, source, target].join("\t"));
}

// go list applies the current build target, build constraints and module resolution.
const packages = execFileSync("go", ["list", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./..."], { cwd: repo, encoding: "utf8" });
for (const line of packages.trim().split("\n")) {
  const [source, ...imports] = line.trim().split(/\s+/);
  edge("go-package", source, "");
  for (const target of imports.filter(p => p.startsWith("sable/"))) edge("go", source, target);
}

// Compare source references with emitted JS to keep erased types out of runtime edges.
const typescript = new Bun.Transpiler({ loader: "ts" });
const javascript = new Bun.Transpiler({ loader: "js" });
for (const file of new Bun.Glob("src/**/*.ts").scanSync(sidecar)) {
  if (file.endsWith(".d.ts")) continue;
  edge("ts-module", file, "");
  const path = join(sidecar, file);
  const source = await Bun.file(path).text();
  const test = file.endsWith(".test.ts") ? "test-" : "";
  const emitted = javascript.scanImports(typescript.transformSync(source));
  const runtimePaths = new Set(emitted.map(i => i.path));
  function record(kind: string, specifier: string) {
    if (!specifier.startsWith(".")) return;
    const target = Bun.resolveSync(specifier, dirname(path));
    edge(`${test}${kind}`, file, relative(sidecar, target));
  }
  for (const item of emitted) record(item.kind === "dynamic-import" ? "dynamic" : "runtime", item.path);
  for (const item of ts.preProcessFile(source).importedFiles) {
    if (!runtimePaths.has(item.fileName)) record("source-only", item.fileName);
  }
}
console.log([...rows].sort().join("\n"));
