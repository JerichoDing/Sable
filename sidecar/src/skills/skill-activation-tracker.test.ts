import { describe, expect, test } from "bun:test";
import {
  extractExplicitSkillSlugs,
  ImplicitReadSkillTracker,
  matchSkillReadPath,
  PendingPromptSkillActivationTracker,
  SKILL_ACTIVATION_ENTRY_TYPE,
  type SkillActivatedEvent,
  type SkillActivationCustomEntry,
} from "./skill-activation-tracker";

describe("PendingPromptSkillActivationTracker (explicit channel)", () => {
  test("extracts deduplicated /skill:<slug> and skillMentions and expands <skill> blocks", async () => {
    const emitted: Array<{ event: SkillActivatedEvent; entry: SkillActivationCustomEntry }> = [];
    const tracker = new PendingPromptSkillActivationTracker({
      now: () => 1700000000000,
      onActivated: (event, entry) => emitted.push({ event, entry }),
    });

    expect(extractExplicitSkillSlugs("Run /skill:docx and /skill:xlsx now", ["docx", "pdf"])).toEqual([
      "docx",
      "pdf",
      "xlsx",
    ]);

    const prepared = await tracker.preparePrompt(
      "Please format this with /skill:docx",
      [
        { slug: "docx", name: "docx", location: "/ws/skills/docx/SKILL.md", content: "# Docx Guide" },
        { slug: "pdf", name: "pdf", location: "/ws/skills/pdf/SKILL.md", content: "# PDF Guide" },
      ],
      ["pdf"],
    );

    expect(prepared.expandedPrompt).toContain('<skill name="pdf" location="/ws/skills/pdf/SKILL.md">');
    expect(prepared.expandedPrompt).toContain("# PDF Guide");
    expect(prepared.expandedPrompt).toContain('<skill name="docx" location="/ws/skills/docx/SKILL.md">');
    expect(prepared.expandedPrompt).toContain("# Docx Guide");
    expect(prepared.expandedPrompt).toContain("Please format this with /skill:docx");
    expect(tracker.hasPending()).toBe(true);

    // Emit on message_start
    const consumed = tracker.consumeOnMessageStart("sess-1", "msg-42");
    expect(consumed).not.toBeNull();
    expect(tracker.hasPending()).toBe(false);
    expect(consumed!.event).toEqual({
      type: "skill-activated",
      sessionId: "sess-1",
      messageId: "msg-42",
      activations: [
        { slug: "pdf", name: "pdf", location: "/ws/skills/pdf/SKILL.md", source: "explicit", timestamp: 1700000000000 },
        { slug: "docx", name: "docx", location: "/ws/skills/docx/SKILL.md", source: "explicit", timestamp: 1700000000000 },
      ],
    });
    expect(consumed!.entry.customType).toBe(SKILL_ACTIVATION_ENTRY_TYPE);
    expect(consumed!.entry.data.messageId).toBe("msg-42");
    expect(emitted.length).toBe(1);

    // Subsequent message_start without new prompt returns null
    expect(tracker.consumeOnMessageStart("sess-1", "msg-43")).toBeNull();
  });
});

describe("ImplicitReadSkillTracker (implicit read channel)", () => {
  test("matches active skills/<slug>/SKILL.md and ignores skills-inactive or unrelated files", () => {
    expect(matchSkillReadPath("/Users/a/.sable/skills/writing-plans/SKILL.md")).toEqual({
      slug: "writing-plans",
      location: "/Users/a/.sable/skills/writing-plans/SKILL.md",
    });
    expect(matchSkillReadPath("/app/resources/default-skills/sable-coach/SKILL.md")).toEqual({
      slug: "sable-coach",
      location: "/app/resources/default-skills/sable-coach/SKILL.md",
    });
    expect(matchSkillReadPath("/Users/a/.sable/skills-inactive/writing-plans/SKILL.md")).toBeNull();
    expect(matchSkillReadPath("/Users/a/.sable/skills/writing-plans/references/other.md")).toBeNull();
  });

  test("emits skill-activated (source: read) on successful read and ignores failed read", () => {
    const events: SkillActivatedEvent[] = [];
    const tracker = new ImplicitReadSkillTracker({
      now: () => 1700000005000,
      onActivated: (evt) => events.push(evt),
    });

    // Successful read
    tracker.onToolExecutionStart({
      toolCallId: "tc-1",
      toolName: "read",
      input: { path: "/project/.pi/skills/in-app-browser/SKILL.md" },
    });
    const ok = tracker.onToolExecutionEnd({
      toolCallId: "tc-1",
      isError: false,
      sessionId: "sess-2",
      messageId: "msg-7",
    });
    expect(ok).not.toBeNull();
    expect(ok!.event).toEqual({
      type: "skill-activated",
      sessionId: "sess-2",
      messageId: "msg-7",
      activations: [
        {
          slug: "in-app-browser",
          location: "/project/.pi/skills/in-app-browser/SKILL.md",
          source: "read",
          timestamp: 1700000005000,
        },
      ],
    });
    expect(ok!.entry.customType).toBe(SKILL_ACTIVATION_ENTRY_TYPE);

    // Failed read must NOT emit activation
    tracker.onToolExecutionStart({
      toolCallId: "tc-2",
      toolName: "read",
      input: { file_path: "/project/.pi/skills/pdf/SKILL.md" },
    });
    const failed = tracker.onToolExecutionEnd({
      toolCallId: "tc-2",
      isError: true,
      sessionId: "sess-2",
      messageId: "msg-8",
    });
    expect(failed).toBeNull();

    // Non-read tool must NOT emit activation
    tracker.onToolExecutionStart({
      toolCallId: "tc-3",
      toolName: "bash",
      input: { path: "/project/.pi/skills/pdf/SKILL.md" },
    });
    expect(
      tracker.onToolExecutionEnd({ toolCallId: "tc-3", isError: false, sessionId: "sess-2" }),
    ).toBeNull();

    expect(events.length).toBe(1);
  });
});
