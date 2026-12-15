"""Exercise the exact checkout from source in a separate, output-free directory."""

import base64
import contextlib
import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

from sdk import managed


def build(target=None):
    sha = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    if sha != os.environ.get("GITHUB_SHA", sha):
        raise ValueError("checkout does not match the event")
    ignored = set(managed()) | {Path("ownership.tsv")}
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        paths = subprocess.check_output(["git", "ls-files", "-z"]).split(b"\0")
        for raw in paths:
            if not raw:
                continue
            src = Path(os.fsdecode(raw))
            if src in ignored:
                continue
            if src.is_symlink() or not src.is_file():
                raise ValueError("unexpected input " + str(src))
            (root / src).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(src, root / src)
        subprocess.run(["make", "sdk"], cwd=root, check=True)
        subprocess.run(["make", "check-sdk", "test"], cwd=root, check=True)
        with contextlib.chdir(root):
            files = {
                str(p): base64.b64encode(p.read_bytes()).decode()
                for p in sorted([*managed(), Path("ownership.tsv")])
            }
        if target:
            target.write_text(
                json.dumps({"sha": sha, "files": files}, separators=(",", ":"))
            )


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--output", type=Path)
    build(parser.parse_args().output)
