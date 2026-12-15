"""Build client-only checkouts and exercise the gates in disposable copies."""

import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def run(root, *args, error=None):
    result = subprocess.run(
        args,
        cwd=root,
        text=True,
        check=False,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    if error is None:
        if result.returncode:
            raise RuntimeError(result.stdout)
        return result.stdout
    if not result.returncode or error not in result.stdout:
        raise RuntimeError(f"expected rejection containing {error!r}: {result.stdout}")


def checkout(root, *sides):
    for name in ("Makefile", "go.mod", "go.sum"):
        shutil.copyfile(ROOT / name, root / name)
    shutil.copytree(ROOT / "tools", root / "tools")
    for side in sides:
        for src in (ROOT / side).rglob("*.proto"):
            if "support" in src.relative_to(ROOT).parts:
                continue
            dest = root / src.relative_to(ROOT)
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(src, dest)


def cropped(side):
    sides = {"common", side}
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        checkout(root, *sides)
        run(root, "make", side, f"PYTHON={sys.executable}")
        run(root, "go", "test", "-mod=readonly", "./...")
        expected = {
            src.relative_to(ROOT): src.read_bytes()
            for name in sides
            for src in (ROOT / name).rglob("*.pb.go")
            if "support" not in src.relative_to(ROOT).parts
        }
        actual = {p.relative_to(root): p.read_bytes() for p in root.rglob("*.pb.go")}
        if not expected or actual != expected:
            raise RuntimeError(f"{side}: standalone and joint outputs differ")
        print(
            f"{side}: standalone generation and compilation passed, {len(actual)} files"
        )


def negatives():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        checkout(root, "business", "common", "openapi")
        shutil.copytree(
            ROOT / "business/support",
            root / "business/support",
            ignore=shutil.ignore_patterns("*.go"),
        )
        shutil.copytree(ROOT / "annotations", root / "annotations")
        generate = (sys.executable, "-B", "tools/generate.py")
        run(root, *generate)

        def reject(path, original, changed, error, *args):
            src = root / path
            text = src.read_text()
            if original not in text:
                raise RuntimeError(f"missing fixture: {path}: {original}")
            try:
                src.write_text(text.replace(original, changed, 1))
                run(root, *generate, *args, error=error)
                print(f"rejected {path}: {error}")
            finally:
                src.write_text(text)

        shared = "common/insights/v1/search.proto"
        business = "business/insights/v1/search.proto"
        opened = "openapi/insights/v1/search.proto"
        for src, dep in (
            (shared, "business/support/identity/v1/identity.proto"),
            (shared, "openapi/oauth/v1/applications.proto"),
            (business, "openapi/oauth/v1/applications.proto"),
            (opened, "business/identity/v1/agents.proto"),
            (business, "business/support/agent/identity/v1/agents.proto"),
        ):
            package = "package aster.insights.v1;"
            reject(
                src,
                package,
                f'{package}\nimport public "{dep}";',
                "foreign import",
                "--surface",
                src.split("/")[0],
            )
        reject(
            shared,
            "string q = 1",
            "string q = 9",
            "wire api/insights/v1/search.proto",
            "--lock",
        )
        reject(
            shared,
            "string q = 1",
            "string q = 9",
            "surface common/insights/v1/search.proto",
            "--surface",
            "common",
        )
        reject(shared, "search:suggest", "search:other", "route or audience mismatch")
        reject(shared, "rpc SuggestSearch", "rpc SuggestNow", "unexpected declaration")
        reject(
            shared,
            'id: "suggestSearch"',
            'id: "issueApplicationAccessToken"',
            "unexpected RPC",
        )
        reject(
            opened,
            "option go_package",
            "message SuggestSearchRequest {}\noption go_package",
            "already defined",
        )
        reject(
            "openapi/insights/v1/shared_http.pb.go",
            "NewSearchAPIHTTPClient",
            "Missing",
            "missing or stale",
            "--check",
        )
        run(root, *generate, "--check")


if __name__ == "__main__":
    for name in ("common", "business", "openapi"):
        cropped(name)
    negatives()
