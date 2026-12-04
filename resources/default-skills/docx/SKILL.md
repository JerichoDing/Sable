---
name: docx
description: 创建、读取、编辑、格式转换和审校 Word 文档（.docx），适用于合同、技术方案、周报、排版文档及批量结构化生成。
version: "1.0.1"
group: "documents"
---

已有模板优先局部编辑，保留页眉、编号和修订记录，按用户要求另存或覆盖。只读审阅可用 pandoc 提取正文；涉及表格、页眉或样式时直接读取相应文档部件。

交付前用 LibreOffice 渲染到独立目录，再逐页核对分页、表格截断和中文字体。内容验收按本次要求核对章节、数字和行列。

```sh
soffice --headless --convert-to pdf --outdir "$preview_dir" "$docx_file"
```
