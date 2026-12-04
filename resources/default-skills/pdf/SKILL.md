---
name: pdf
description: 读取、提取文本与表格、拆分合并、批注、生成及转换 PDF 文件，适用于合同审阅、研报提取、表单处理与版面导出。
version: "1.0.1"
group: "documents"
---

先检查页数、加密状态和文字层。长文按相关页提取；表格需核对行列，提取为空或顺序错乱时查看页面图像，必要时 OCR。

```sh
pdfinfo "$pdf"
pdftotext -layout -f "$first" -l "$last" "$pdf" -
pdftoppm -png -r 150 -f "$first" -l "$last" "$pdf" "$preview_dir/page"
```

拆并页面时保留矢量内容。填写表单先核对字段名和类型；平面表单需按页面坐标核对填入位置。新建文档选用覆盖所需字形的字体。交付前核对页数，并在渲染页上检查缺字、遮挡和意外空白。
