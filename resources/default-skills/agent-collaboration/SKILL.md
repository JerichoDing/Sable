---
name: agent-collaboration
description: 对独立且需要分离上下文的任务使用 Sable 协作子会话，并等待结果后交付。
version: "1.0.0"
group: "core"
---

# agent-collaboration

先检查当前工具列表中的委派/协作工具（`delegate_*` / `collab_*`）及其参数。仅在任务确实需要独立上下文时委派；传递具体目标、项目边界与验收条件。保存返回的委派 ID，使用等待与结果读取工具收敛，不能把委派受理当作完成。简单搜索和单文件修改直接处理。不要用 `bash` 或写会话文件伪造子会话。未提供的能力（子会话代答等）不可假装执行。
