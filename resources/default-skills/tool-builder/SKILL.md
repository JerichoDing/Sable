---
name: tool-builder
description: 创建、编辑和调试 Pilot 自定义 HTTP 工具，复用 API 的参数和认证方式。
version: 1.0.0
---

# tool-builder

使用当前工具列表中的 http_tools 管理接口。先确认 HTTP 方法、固定 URL、参数 JSON Schema、请求体与返回值；凭据只通过应用凭据入口保存引用，不写入 Skill、URL 或配置正文。工具创建后默认禁用，用户启用后新会话加载。测试有副作用的 API 前需要该操作的授权。不要读写 Proma chat-tools.json，不要承诺不存在的 Chat 模式。若当前未提供 http_tools，明确说明服务尚不可用。
