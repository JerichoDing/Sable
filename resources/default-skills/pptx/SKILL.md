---
name: pptx
description: 创建、读取、修改、审校和导出 PowerPoint 演示文稿（.pptx），适用于汇报、方案宣讲、产品演示与批量更新页内容。
version: "1.0.1"
group: "documents"
---

局部改稿保留母版、动画、备注和页面顺序。新稿先确定每页要传达的结论，再选图表、对比或时间线；保持图片纵横比和整套字体层级。

在独立目录渲染，检查实际字形、重叠、裁切和表格。缺少渲染器时检查所有幻灯片的形状边界与文字完整性，交付时说明视觉核验条件。

```sh
soffice --headless --convert-to pdf --outdir "$preview_dir" "$deck"
pdftoppm -png -r 150 "$preview_pdf" "$preview_dir/slide"
```
