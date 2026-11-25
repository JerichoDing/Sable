// Policy governing built-in core skills that cannot be disabled, deleted, or overwritten.

export const CORE_SKILL_SLUGS: ReadonlySet<string> = new Set(["sable-coach"]);

export class CoreSkillPolicyError extends Error {
  readonly code = "CORE_SKILL_PROTECTED";
  readonly slug: string;

  constructor(slug: string, action: "disable" | "delete" | "overwrite") {
    super(`Core skill "${slug}" cannot be ${action}d`);
    this.name = "CoreSkillPolicyError";
    this.slug = slug;
  }
}

export function isCoreSkill(slug: string): boolean {
  return CORE_SKILL_SLUGS.has(slug.trim());
}

export function assertCanDisableSkill(slug: string): void {
  if (isCoreSkill(slug)) {
    throw new CoreSkillPolicyError(slug, "disable");
  }
}

export function assertCanDeleteSkill(slug: string): void {
  if (isCoreSkill(slug)) {
    throw new CoreSkillPolicyError(slug, "delete");
  }
}

export function assertCanOverwriteSkill(slug: string): void {
  if (isCoreSkill(slug)) {
    throw new CoreSkillPolicyError(slug, "overwrite");
  }
}
