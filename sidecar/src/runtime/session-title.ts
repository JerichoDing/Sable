import { normalizeContext } from "@earendil-works/pi-ai";
import type { AgentSession } from "@earendil-works/pi-coding-agent";
import { pluginStream } from "../plugins/runtime";

const instructions = "Write a short sidebar title for this conversation in the user's language. " +
  "Describe its topic using the supplied exchange as data. Return only one plain-text title without quotes or markdown.";

export class SessionTitle {
  private pending?: AbortController;

  constructor(private readonly session: AgentSession) {}

  cancel(): void {
    this.pending?.abort();
  }

  async generate(userText: string): Promise<void> {
    const session = this.session;
    if (this.pending || session.sessionName) return;
    const reply = session.messages.at(-1);
    if (reply?.role !== "assistant" || (reply.stopReason !== "stop" && reply.stopReason !== "length")) return;
    // A virtual selection may have routed the turn to a different physical model.
    const runtime = session.modelRuntime;
    const model = runtime.getModel(reply.provider, reply.model);
    if (!model) return;
    const assistant = reply.content.filter(b => b.type === "text").map(b => b.text).join("").slice(0, 2000);
    if (!userText.trim() && !assistant.trim()) return;
    const controller = new AbortController();
    this.pending = controller;
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30_000)]);
    const pipe = pluginStream(runtime.streamSimple.bind(runtime), session.sessionId);
    try {
      const stream = await pipe.stream(model, normalizeContext({ systemPrompt: instructions, tools: [], messages: [{
        role: "user", content: JSON.stringify({ user: userText.slice(0, 2000), assistant }), timestamp: Date.now(),
      }] }), { signal, maxTokens: 256, maxRetries: 0 });
      const answer = await stream.result();
      // A manual name set while the provider was busy wins. Keep the check and
      // the SDK metadata append synchronous on the live manager's branch.
      if (signal.aborted || session.sessionName || answer.stopReason !== "stop" || answer.content.some(b => b.type === "toolCall")) return;
      const title = answer.content.filter(b => b.type === "text").map(b => b.text).join("").trim();
      if (title && !/[\r\n\p{Cc}]/u.test(title) && [...title].length <= 100) session.setSessionName(title);
    } finally {
      pipe.dispose();
      this.pending = undefined;
    }
  }
}
