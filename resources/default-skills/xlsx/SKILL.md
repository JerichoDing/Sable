---
name: xlsx
description: 创建、读取、清洗、分析、套公式与导出 Excel 工作簿（.xlsx / .csv），适用于财务报表、数据透视、批量整理与多表建模。
version: "1.0.1"
group: "documents"
---

# 电子表格处理（XLSX）

在 Sable 中处理 `.xlsx` / `.csv` 文件时，使用 `bash`（Python / Node）配合 `read` / `write` / `edit` 执行确定性的数据读写与公式校验。

## 1. 检查工作簿结构

对已有 `.xlsx`，先用 `bash` 跑一小段 `python3`（`openpyxl` 或 `pandas`）探查：

- 列出所有工作表名、行列尺寸、合并单元格与表头位置。
- 区分**原始公式**（`data_only=False`）与**缓存计算值**（`data_only=True`），避免误把公式覆写成死数字。
- 对超大 `.csv` 或多表文件，只抽样打印前几行与汇总统计，不要整表倾倒到上下文。

## 2. 创建与修改原则

- **优先使用活公式**：汇总、占比、同比/环比、查找关联优先写入标准 Excel 公式（如 `SUM`、`AVERAGE`、`IFERROR`、`XLOOKUP`/`INDEX+MATCH`），而非仅写入静态计算结果。
- **保护既有模板**：修改已有 `.xlsx` 时使用 `openpyxl.load_workbook(...)` 保留原有样式、列宽、条件格式和数据验证；先写到新文件或按用户要求覆盖。
- **清晰排版与可读性**：
  - 明确数字格式（货币 `#,##0.00`、百分比 `0.0%`、日期 `yyyy-mm-dd`）。
  - 合理设置列宽、表头加粗与冻结首行，避免 `###` 溢出。
  - 原始数据表与汇总分析表分离，关键假设集中在参数区。

## 3. 公式重算与零错误校验

- `openpyxl` 写入公式后不会自动更新缓存值；若本地安装了 `soffice`（LibreOffice），可通过无头重算验证公式：
  `soffice --headless --convert-to xlsx --outdir /tmp/recalc output.xlsx`（或转 PDF 抽查版面）。
- 对重算后的文件运行 `python3 <技能目录>/check_errors.py <文件.xlsx>`（依赖 openpyxl）。它检查已存储的单元格错误；未重算的文件可能缺少公式结果。
- 核对关键合计行与源数据总和一致后，清理临时文件并报告输出路径与核心指标摘要。
