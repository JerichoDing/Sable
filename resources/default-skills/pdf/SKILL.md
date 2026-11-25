---
name: pdf
description: 读取、提取文本与表格、拆分合并、批注、生成及转换 PDF 文件，适用于合同审阅、研报提取、表单处理与版面导出。
version: "1.0.0"
group: "documents"
---

# PDF 文档处理

在 Sable 中处理 `.pdf` 文件时，结合 `read`（支持查看渲染页图或文本文件）与 `bash` 中的本地 PDF 工具链完成解析与生成。

## 1. 检测本地工具链

先用 `bash` 确认可用工具，按需选择最稳妥的方案：

- Python：`pypdf` / `pypdfium2` / `pdfplumber` / `pymupdf`（`fitz`） / `reportlab` / `weasyprint`
- CLI：`pdftotext`、`pdfinfo`、`pdftoppm`、`qpdf`、`pdfunite`、`soffice`

## 2. 读取、提取与扫描件处理

- **元数据与页数**：先用 `pdfinfo` 或 `pypdf` 查看页数、加密状态与目录书签，长文档按页段读取，避免一次倾倒全部文本。
- **纯文本提取**：优先 `pdftotext -layout input.pdf -` 或 `pypdf` / `fitz`。
- **表格提取**：优先 `pdfplumber` 提取结构化行列并校验列对齐。
- **扫描件或复杂版面**：若提取文本为空或乱码，用 `pdftoppm -png -r 150 -f <start> -l <end> input.pdf /tmp/page` 转为图片，再用 `read` 查阅对应页或调用本机 OCR 工具提取文字。

## 3. 拆分、合并、表单与生成

- **合并 / 拆分 / 旋转 / 去密码**：优先 `qpdf` 或 `pypdf` 编写确定性脚本，不破坏矢量清晰度。
- **填写可编辑表单**：先检查 PDF AcroForm 字段名与类型，再通过 `pypdf` 填值并验证输出；非交互式表单按坐标精确叠加文字并渲染核对。
- **生成新 PDF**：
  - 排版报告或卡片式文档：优先编写干净 HTML/CSS 后通过无头浏览器或 `weasyprint` 导出 PDF，或使用 `reportlab` 精确绘制。
  - 确保显式配置中文字体与页边距，防止方块字或表格跨页断行难看。

## 4. 交付校验

- 核对输出 PDF 页数、文件大小及关键页面渲染效果，确认无缺字、遮挡或空白页。
- 清理临时渲染图和中间文件，向用户汇报输出路径与处理摘要。
