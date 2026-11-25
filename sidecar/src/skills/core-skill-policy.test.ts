import { describe, expect, test } from "bun:test";
import {
  assertCanDeleteSkill,
  assertCanDisableSkill,
  assertCanOverwriteSkill,
  CORE_SKILL_SLUGS,
  CoreSkillPolicyError,
  isCoreSkill,
} from "./core-skill-policy";

describe("core-skill-policy", () => {
  test("recognizes sable-coach as the core skill and allows non-core slugs", () => {
    expect(CORE_SKILL_SLUGS.has("sable-coach")).toBe(true);
    expect(isCoreSkill("sable-coach")).toBe(true);
    expect(isCoreSkill("in-app-browser")).toBe(false);
    expect(isCoreSkill("docx")).toBe(false);
  });

  test("refuses disable, delete, and overwrite of core skills", () => {
    expect(() => assertCanDisableSkill("sable-coach")).toThrow(CoreSkillPolicyError);
    expect(() => assertCanDeleteSkill("sable-coach")).toThrow(CoreSkillPolicyError);
    expect(() => assertCanOverwriteSkill("sable-coach")).toThrow(CoreSkillPolicyError);

    expect(() => assertCanDisableSkill("docx")).not.toThrow();
    expect(() => assertCanDeleteSkill("docx")).not.toThrow();
    expect(() => assertCanOverwriteSkill("docx")).not.toThrow();
  });
});
