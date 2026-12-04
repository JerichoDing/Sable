"""Report stored Excel errors in a recalculated workbook, including hidden sheets."""
import sys

from openpyxl import load_workbook


def check(path):
    workbook = load_workbook(path, read_only=True, data_only=True)
    count = 0
    try:
        for sheet in workbook.worksheets:
            # Producers can leave stale worksheet dimensions after appending rows.
            sheet.reset_dimensions()
            for row in sheet.rows:
                for cell in row:
                    if cell.data_type == "e":
                        print(f"{sheet.title}!{cell.coordinate}: {cell.value}", file=sys.stderr)
                        count += 1
    finally:
        workbook.close()
    print(f"{count} stored error cells")
    return count != 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: python3 check_errors.py RECALCULATED.xlsx")
    sys.exit(check(sys.argv[1]))
