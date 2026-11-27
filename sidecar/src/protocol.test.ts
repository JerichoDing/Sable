import { expect, test } from "bun:test";
import { resolve } from "node:path";
import ts from "typescript";
import { buildRouteTable } from "./rpc";

// Check the two source declarations directly so formatting, embedded Go fields,
// and inherited TS properties do not change the contract inventory.
const root = resolve(import.meta.dir, "../..");
const result = Bun.spawnSync(["go", "run", "sidecar/scripts/protocol-inventory.go"], { cwd: root });
if (result.exitCode !== 0) throw new Error(`Go protocol inventory failed: ${result.stderr.toString()}`);
const go: { fields: Record<string, Record<string, boolean>>; events: string[]; methods: string[] } = JSON.parse(result.stdout.toString());

const path = resolve(import.meta.dir, "protocol.ts");
const program = ts.createProgram([path], { types: [], strict: true });
const checker = program.getTypeChecker();
const declarations = program.getSourceFile(path)!.statements;
const interfaces = declarations.filter(ts.isInterfaceDeclaration);

function literalValues(type: ts.Type): string[] {
  if (!type.isUnion()) throw new Error(`Expected a literal union, got ${checker.typeToString(type)}`);
  return type.types.map(member => {
    if (!member.isStringLiteral()) throw new Error(`Expected a string literal, got ${checker.typeToString(member)}`);
    return member.value;
  }).sort();
}

test("forward client methods and Request.method match registered RPCs", () => {
  const request = interfaces.find(i => i.name.text === "Request")!;
  const method = checker.getTypeAtLocation(request).getProperty("method")!;
  const routes = [...buildRouteTable().keys()].sort();
  expect(literalValues(checker.getTypeOfSymbolAtLocation(method, request))).toEqual(routes);
  expect(go.methods).toEqual(routes);
});

test("EventType matches Go event constants", () => {
  const events = declarations.filter(ts.isTypeAliasDeclaration).find(t => t.name.text === "EventType")!;
  expect(literalValues(checker.getTypeAtLocation(events))).toEqual(go.events);
});

test("mirrored wire objects agree on JSON property names and optionality", () => {
  const names = interfaces.map(i => i.name.text);
  expect(new Set(names).size).toBe(names.length); // Interface merging can mask duplicate declarations.
  const remaining = new Set(Object.keys(go.fields));
  for (const declaration of interfaces) {
    const name = declaration.name.text;
    if (name === "CancelNotification") continue; // Go sends this notification inline in transport.go.
    const goName = name === "RpcError" ? "Error" : name;
    const fields = Object.fromEntries(checker.getTypeAtLocation(declaration).getProperties().map(property => [
      property.name, Boolean(property.flags & ts.SymbolFlags.Optional),
    ]));
    expect(fields, name).toEqual(go.fields[goName]);
    remaining.delete(goName);
  }
  // These TS responses are inferred in rpc/resources.ts. The config uses Omit<McpServerConfig, "name">.
  expect([...remaining].sort()).toEqual(["ListMCPServersResponse", "ListSkillsResponse", "McpServerConfigData"]);
});
