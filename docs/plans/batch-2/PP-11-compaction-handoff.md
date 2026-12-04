# PP-11 会话压缩与交接实施计划

暴露 Pi SDK 0.85.1 已有的手动/自动 compaction 能力，把压缩摘要以可读 checkpoint 写入当前会话工作台，并让 Chat 在不改变 SDK 恢复真相源的前提下提供可控入口与状态反馈。

本计划已归档。实际交付、偏差及未验项目见[当轮交接](../../handoff/PP-11-compaction-handoff.md)。现行实现可从[相关源码或测试](../../../sidecar/src/runtime/compaction-context.test.ts)追溯。
