# PP-09 终端双轨实施计划

将现有用户可见 PTY 与 Agent 侧 Pi bash 明确拆成两条互不复用的执行路径，并让 Agent 命令输出在 Chat 与终端页可读、可截断、可回放，同时保持现有 Abort/Close 生命周期语义。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-09-terminal-dual.md)。现行实现可从[相关源码或测试](../../../internal/term/agent_test.go)追溯。
