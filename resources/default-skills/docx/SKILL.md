---
name: docx
description: 创建、读取、编辑、格式转换和审校 Word 文档（.docx），适用于合同、技术方案、周报、排版文档及批量结构化生成。
version: "1.0.0"
group: "documents"
---

# Word 文档处理（DOCX）

在 Sable 中处理 `.docx` 文件时，使用 `bash` 结合本地脚本工具与 `read` / `write` / `edit` 协作完成，遵循以下流程。

## 1. 先检查环境与原始文件

在执行转换或修改前，先用 `bash` 确认本地可用工具与文件结构：

- 文本与结构提取：优先 `python3`（`python-docx` / `zipfile` + `xml.etree.ElementTree`）或 `pandoc`。
- 格式转换与渲染预览：检查 `soffice`（LibreOffice）与 `pdftoppm` / `qlmanage`。
- 如需修改已有 `.docx`，先备份或输出到新文件路径，避免覆盖用户原稿。

## 2. 读取与提取内容

- **轻量提取文本与表格**：使用 `python3` 读取 `python-docx` 段落、标题层级、表格与页眉页脚；若未安装 `python-docx`，可直接用标准库 `zipfile` 解压 `word/document.xml` 解析 `<w:p>` 与 `<w:tbl>`。
- **转为 Markdown 审阅**：`pandoc input.docx -t gfm -o preview.md`，再用 `read` 精确查阅长文。

## 3. 创建与编辑 `.docx`

- **从结构化数据或模板生成**：
  - 使用 `python3`（`python-docx`）或 Node（`docx` 包）以编程方式创建标题样式、列表、表格、页码和图片嵌入。
  - 若已有 Markdown 草稿，可用 `pandoc draft.md -o output.docx --reference-doc=template.docx` 保持企业或项目模板样式。
- **保留原有复杂样式与修订**：
  - 优先在原 `.docx` 模板上局部替换文本/表格，不轻易重建整个文档导致页眉、样式表或编号丢失。
  - 涉及底层 OOXML 编辑时，解压 `.docx` 到临时目录，用 `edit` 或脚本修改 XML 后保持原有压缩目录结构重新打包为 `.docx`。

## 4. 质量与视觉核验

- 若系统安装了 `soffice`，可执行 `soffice --headless --convert-to pdf output.docx` 并转为图片或检查页数，确认无乱码、表格截断或分页错位。
- 用 `python3` 重新打开生成的 `.docx`，校验所有必需章节、关键数值和表格行列数无遗漏。
- 完成后清理临时解压目录，向用户报告最终文件路径与变更摘要。
