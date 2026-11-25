import type { TransportPlugin } from "./host";
import { transformText, discoverFields } from "./masking";

export const privacyPlugin: TransportPlugin = {
  id: "privacy", name: "内容脱敏", description: "发送前替换密钥、密码、邮箱、中国大陆手机号及自定义词，回复和工具参数在本地恢复", defaultEnabled: true, order: 10,
  start(_info, config, session) {
    // Per-content stream buffers keep interleaved thinking/tool/text separate.
    const buffers = new Map<string, string>();
    return {
      request(value) {
        discoverFields(value, session, config.words);
        // Two passes discover all known values before replacing across fields.
        transformText(value, s => session.mask(s, config.words));
        return transformText(value, s => session.mask(s, config.words));
      },
      event(value) {
        const raw = value as any;
        const out = transformText(raw, s => session.restore(s));
        if (/^(text|thinking|toolcall)_delta$/.test(raw.type)) {
          const key = `${raw.type}:${raw.contentIndex}`;
          const text = (buffers.get(key) ?? "") + raw.delta;
          const stable = session.stable(text);
          out.delta = session.restore(stable, raw.type === "toolcall_delta");
          buffers.set(key, text.slice(stable.length));
        }
        // Partial snapshots must not expose half a token either. Terminal
        // snapshots restore whole arguments before Pi can execute tools.
        if (out.partial && !raw.type.endsWith("_end")) {
          for (const block of out.partial.content ?? []) {
            if (block.type === "text") block.text = session.stable(block.text);
            if (block.type === "thinking") block.thinking = session.stable(block.thinking);
          }
        }
        const ending = /^(text|thinking|toolcall)_end$/.exec(raw.type);
        if (ending) {
          const type = ending[1] + "_delta";
          const key = `${type}:${raw.contentIndex}`;
          const buffer = buffers.get(key);
          buffers.delete(key);
          if (buffer) {
            const rest = session.restore(buffer, type === "toolcall_delta");
            if (rest) return [{ type, contentIndex: raw.contentIndex, delta: rest, partial: out.partial }, out];
          }
        }
        return out;
      },
    };
  },
};
