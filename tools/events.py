"""Generate internal event bindings independently of the HTTP surfaces."""

import argparse
import os
import tempfile
from pathlib import Path

from generate import ROOT, check_protoc, plugin, run
from google.protobuf.descriptor_pb2 import FileDescriptorSet


def sources(root):
    if root.is_symlink() or root.resolve() != root:
        raise ValueError(f"unsafe event root: {root}")
    inputs = []
    for path in root.rglob("*"):
        if path.is_symlink() or path.resolve() != path:
            raise ValueError(f"unsafe event path: {path}")
        if path.suffix == ".proto":
            # A leading dash or @ must never become a protoc option or response file.
            inputs.append("./" + path.relative_to(root).as_posix())
    if not inputs:
        raise ValueError("no event contracts")
    return sorted(inputs)


def check_imports(root, inputs, work):
    # Check resolved dependencies, including public imports and local shadows.
    descriptor = work / "events.bin"
    run("protoc", "-I.", f"--descriptor_set_out={descriptor}", *inputs, cwd=root)
    for file in FileDescriptorSet.FromString(descriptor.read_bytes()).file:
        for dep in file.dependency:
            if dep.startswith(("business/", "openapi/", "common/")):
                raise ValueError(f"foreign import in {file.name}: {dep}")


def generate(root, check):
    inputs = sources(root)
    existing = {p.relative_to(root) for p in root.rglob("*.pb.go")}
    expected = {Path(name).with_suffix(".pb.go") for name in inputs}
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        work = Path(tmp)
        check_imports(root, inputs, work)
        out = work / "generated"
        out.mkdir()
        run("protoc", "-I.", *plugin("go", out), *inputs, cwd=root)
        generated = {p.relative_to(out) for p in out.rglob("*") if p.is_file()}
        if generated != expected:
            raise ValueError(f"unexpected plugin outputs: {generated ^ expected}")
        if existing - expected:
            raise ValueError(f"unexpected event bindings: {existing - expected}")
        for path in sorted(expected):
            src, dest = out / path, root / path
            if not check:
                src.replace(dest)
            elif path not in existing or dest.read_bytes() != src.read_bytes():
                raise ValueError(f"missing or stale event binding: {path}")


if __name__ == "__main__":
    os.chdir(ROOT)
    parser = argparse.ArgumentParser()
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    check_protoc()
    generate(ROOT / "events", args.check)
