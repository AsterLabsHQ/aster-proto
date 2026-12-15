"""Regenerate after resolving source conflicts, staging only conflicted generated files."""

import re
import subprocess

from sdk import SDKS
from surfaces import COUNTS


def resolve():
    unresolved = (
        subprocess.check_output(["git", "diff", "--name-only", "--diff-filter=U", "-z"])
        .decode()
        .strip("\0")
        .split("\0")
    )
    roots = "|".join([*SDKS.values(), *COUNTS])
    generated = re.compile(
        rf"ownership\.tsv|(?:{roots})/(?:[a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+\.pb(?:\.validate)?\.go"
    )
    if not all(generated.fullmatch(p) for p in unresolved):
        raise SystemExit(
            "First resolve and stage all source conflicts. No outputs staged."
        )
    subprocess.run(["make", "sdk"], check=True)
    subprocess.run(["git", "add", "-A", "--", *unresolved], check=True)


if __name__ == "__main__":
    resolve()
