# PP-15 模型深度能力实施计划

**Goal:** 补齐会话 thinking 档位、效率模式和委派指定模型三个最小能力，并保持 SDK 负责真实模型能力裁剪。

**Architecture:** `SessionRequest` 携带新会话的 thinking level/efficiency mode；已有会话通过 `setThinkingLevel` RPC 调用 SDK `AgentSession.setThinkingLevel`，SDK 按模型能力 clamp。效率模式只追加轻量 system prompt 规范，不伪造模型能力。委派工具的可选 model 透传到子会话 SessionRequest。

**Scope:** 首版不做模型市场、模型能力探测页、跨会话全局 thinking 默认持久化；显示和行为以当前会话为准。
