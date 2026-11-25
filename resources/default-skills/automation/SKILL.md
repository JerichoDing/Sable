---
name: automation
description: 用 Pilot 自动化工具管理定时运行的 Agent 任务，包括查询、创建、修改、暂停和运行。
version: 1.0.0
---

# automation

使用当前工具列表中的 automation 工具；先 list 检查重复目标，再 get 查看已有配置。任务必须指定工作区、明确提示词和调度，推荐同日复用。支持 interval/daily/weekly/monthly/once；窗口与运行日只用于 interval，结束时间不包含在窗口内。运行次数只计成功和失败。创建的任务默认暂停，用户在自动化界面配置并授权后启用。Agent 不能扩大授权。不要用系统 cron、日历或直接写 automations.json 替代应用任务。实际运行结果从 history 读取，受理不等于完成。
