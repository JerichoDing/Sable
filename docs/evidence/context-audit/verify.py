"""Reconstruct and verify this audit's input corpus from Git objects."""
import csv
from hashlib import sha256
from pathlib import Path
import re
import subprocess
import sys
import tempfile


AUDIT = Path(__file__).resolve().parent
REPO = AUDIT.parents[2]


def rows(name):
    with (AUDIT / name).open(encoding="utf-8", newline="") as stream:
        return list(csv.DictReader(stream, delimiter="\t"))


def check(current=False):
    inventory = rows("inventory.tsv")
    covered = {}
    for ledger in ("core", "history", "skills", "specifications"):
        for row in rows(ledger + ".tsv"):
            numbers = covered.setdefault(row["path"], set())
            for first, last in re.findall(r"(\d+)(?:-(\d+))?", row["baseline_lines"]):
                numbers.update(range(int(first), int(last or first) + 1))

    with tempfile.TemporaryDirectory() as work:
        temp = Path(work)
        for entry in inventory:
            path = entry["path"]
            revision = entry["baseline_commit"].split()[0]
            data = subprocess.check_output(["git", "show", f"{revision}:{path}"], cwd=REPO)
            target = temp / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)
        subprocess.run(["git", "apply", str(AUDIT / "baseline.patch")], cwd=temp, check=True)
        for entry in inventory:
            path = entry["path"]
            data = (temp / path).read_bytes()
            if len(data) != int(entry["baseline_bytes"]) or sha256(data).hexdigest() != entry["baseline_sha256"]:
                raise ValueError(f"{path}: baseline differs")
            if current:
                file = REPO / path
                size = file.stat().st_size if file.is_file() else 0
                if size != int(entry["after_bytes"]):
                    raise ValueError(f"{path}: working tree has changed since the audit")
            if entry["scope"] != "文档":
                continue
            for number, line in enumerate(data.decode().splitlines(), 1):
                text = line.strip()
                if not text or text.startswith(("#", "```")) or not text.strip(" |:->*~="):
                    continue
                if number not in covered.get(path, ()):
                    raise ValueError(f"{path}:{number}: missing classification")
    print(f"Verified {len(inventory)} baseline files and all document body line references.")


if __name__ == "__main__":
    check(current="--current" in sys.argv[1:])
