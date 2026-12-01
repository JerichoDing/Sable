// 路由表测试：方法集合快照 + 未知方法行为 + 域归属。
// why: 路由表是唯一的注册点——方法集合回归（漏注册 = Go 侧直接
// 拿到 -32601）靠快照兜底。
// 新增方法按 additive 扩展，不递增协议版本。
import { describe, expect, test } from "bun:test";
import { buildRouteTable } from "./index";
import { sessionRoutes } from "./sessions";
import { modelRoutes } from "./models";
import { resourceRoutes } from "./resources";
import { importRoutes } from "./import";
import { permissionRoutes } from "./permissions";
import { diagnosticsRoutes } from "./diagnostics";

describe("buildRouteTable", () => {
  test("覆盖协议 v1 方法集合（快照）", () => {
    const table = buildRouteTable();
    expect([...table.keys()].sort()).toEqual([
      "abort",
      "acknowledgeSideQuestion",
      "archiveMemory",
      "batchImportSkills",
      "cancelSideQuestion",
      "closeSession",
      "compactSession",
      "configureNative",
      "connectMCPServer",
      "createSession",
      "createSessionTopic",
      "createSkillEntry",
      "deleteMCPServer",
      "deleteSession",
      "deleteSessionMessage",
      "deleteSessionTopic",
      "deleteSkill",
      "deleteSkillEntry",
      "editSessionMessage",
      "getCLIIntegrationStatuses",
      "getMemoryPreferences",
      "getSessionArchived",
      "getSkillUsage",
      "hello",
      "importSession",
      "inspectProvider",
      "installSkill",
      "listIntegrationCatalog",
      "listMCPServers",
      "listMemory",
      "listModels",
      "listOtherWorkspaceSkills",
      "listSessionTopics",
      "listSessions",
      "listSkillFiles",
      "listSkills",
      "moveSession",
      "prompt",
      "quiesceRun",
      "readMemory",
      "readRunResult",
      "readSession",
      "readSkill",
      "readSkillFile",
      "refreshMCPServers",
      "reloadMCP",
      "renameSession",
      "renameSkillEntry",
      "resolvePermission",
      "resolveQuestion",
      "runStatus",
      "saveSkill",
      "searchSessions",
      "setCLIIntegrationEnabled",
      "setMCPConfig",
      "setMCPEnabled",
      "setMemoryPreferences",
      "setModelsConfig",
      "setSessionArchived",
      "setSessionModel",
      "setSessionPinned",
      "setSkillEnabled",
      "setThinkingLevel",
      "sideQuestion",
      "steerSession",
      "subscriptionAuth",
      "telemetryDiagnostics",
      "transportPlugins",
      "updateSkillFromSource",
      "upsertMCPServer",
      "validateMCPServer",
      "writeMemory",
      "writeSkillFile",
    ]);
  });
  test("各方法注册到所属域（引用相等，防串域）", () => {
    const table = buildRouteTable();
    expect(table.get("hello")).toBe(sessionRoutes.hello);
    expect(table.get("createSession")).toBe(sessionRoutes.createSession);
    expect(table.get("prompt")).toBe(sessionRoutes.prompt);
    expect(table.get("compactSession")).toBe(sessionRoutes.compactSession);
    expect(table.get("installSkill")).toBe(resourceRoutes.installSkill);
    expect(table.get("readSkill")).toBe(resourceRoutes.readSkill);
    expect(table.get("saveSkill")).toBe(resourceRoutes.saveSkill);
    expect(table.get("setSkillEnabled")).toBe(resourceRoutes.setSkillEnabled);
    expect(table.get("setThinkingLevel")).toBe(sessionRoutes.setThinkingLevel);
    expect(table.get("setSessionModel")).toBe(sessionRoutes.setSessionModel);
    expect(table.get("steerSession")).toBe(sessionRoutes.steerSession);
    expect(table.get("inspectProvider")).toBe(modelRoutes.inspectProvider);
    expect(table.get("listModels")).toBe(modelRoutes.listModels);
    expect(table.get("setModelsConfig")).toBe(modelRoutes.setModelsConfig);
    expect(table.get("listSkills")).toBe(resourceRoutes.listSkills);
    expect(table.get("connectMCPServer")).toBe(resourceRoutes.connectMCPServer);
    expect(table.get("importSession")).toBe(importRoutes.importSession);
    expect(table.get("resolvePermission")).toBe(permissionRoutes.resolvePermission);
    expect(table.get("telemetryDiagnostics")).toBe(diagnosticsRoutes.telemetryDiagnostics);
  });

  test("未知方法 get 不到（main.ts 据此回 -32601）", () => {
    const table = buildRouteTable();
    expect(table.get("noSuchMethod")).toBeUndefined();
    expect(table.get("")).toBeUndefined();
  });
});
