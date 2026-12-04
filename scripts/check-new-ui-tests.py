#!/usr/bin/env python3
"""Run UI tests introduced since the supplied Git revision five times."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys


def diff(*args):
    return subprocess.check_output(
        ["git", "diff", "--no-ext-diff", "--no-renames", *args]
    ).decode()


def main(base):
    roots = ["internal/app", "internal/chat", "internal/components", "internal/business/components"]
    paths = diff("--name-only", "--diff-filter=AM", "-z", base, "--", *roots)
    packages = {}
    for path in filter(None, paths.split("\0")):
        if path.endswith("_test.go"):
            patch = diff("--unified=0", base, "--", path)
            names = re.findall(r"^\+func (Test\w+)\s*\(", patch, re.MULTILINE)
            if names:
                packages.setdefault(str(Path(path).parent), set()).update(names)

    env = {**os.environ, "MYGO_PI_SIDECAR": str(Path("sidecar/dist/pi-sidecar").resolve())}
    for package, names in sorted(packages.items()):
        pattern = "^(" + "|".join(sorted(names)) + ")$"
        args = ["go", "test", "-json", "-count=5", "-run", pattern, "./" + package]
        print(" ".join(args), flush=True)
        result = subprocess.run(args, stdout=subprocess.PIPE, env=env, text=True)
        counts = dict.fromkeys(names, 0)
        for line in result.stdout.splitlines():
            event = json.loads(line)
            if event["Action"] == "pass" and event.get("Test") in counts:
                counts[event["Test"]] += 1
        if result.returncode or any(count != 5 for count in counts.values()):
            print(result.stdout)
            sys.exit(f"Expected five passes for each new test, observed {counts}")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: scripts/check-new-ui-tests.py BASE")
    main(sys.argv[1])
