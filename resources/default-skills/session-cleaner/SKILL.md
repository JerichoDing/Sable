---
name: session-cleaner
description: 渐进读取和导出 Pilot 历史会话，回答过去讨论或整理会话记录的问题。
version: 1.0.0
---

# session-cleaner

使用当前工具列表中的 session_history 工具，先 list/search 定位会话，再 read 分页读取相关片段。所有范围必须限定当前项目或用户指定项目；不读取其他项目补足证据。每批至多三个会话；够用即停止。需要 Markdown 产物时用 write 保存读取结果并保留会话 ID 与时间来源。不要直接解析整个 SDK JSONL，也不要调用 Proma CLI。若 session_history 未提供，说明当前会话工具不可用，可使用应用历史页查看。
