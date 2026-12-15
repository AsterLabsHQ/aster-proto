"""Build both API surfaces and validate the backwards-compatible export."""

import argparse
import hashlib
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

from google.protobuf import descriptor_pb2
from export import assemble
from projection import Contract

HERE = Path("tools")
ROOT = Path(__file__).resolve().parents[1]


def run(*args, cwd=None):
    return subprocess.check_output(args, cwd=cwd, text=True).strip()


def hashes(files):
    return {
        f.name: hashlib.sha256(f.SerializeToString(deterministic=True)).hexdigest()
        for f in files
    }


def load_lock(path):
    return {
        name: sha
        for sha, name in (line.split() for line in path.read_text().splitlines())
    }


def digest(value):
    return hashlib.sha256(
        json.dumps(
            value, sort_keys=True, ensure_ascii=False, separators=(",", ":")
        ).encode()
    ).hexdigest()


def compare(expected, actual, label):
    errors = [
        f"{label} {k}"
        for k in sorted(expected.keys() | actual.keys())
        if expected.get(k) != actual.get(k)
    ]
    if errors:
        raise ValueError("migration baseline mismatch: " + ", ".join(errors[:20]))


def check_baseline(doc):
    expected = {}
    for line in (HERE / "baseline.tsv").read_text().splitlines():
        if line.startswith("#"):
            continue
        method, path, oid, *_, sha = line.split("\t")
        expected[method + " " + path] = (oid, sha)
    actual = {}
    for path, entry in doc["paths"].items():
        for method, operation in entry.items():
            if method != "parameters":
                actual[method.upper() + " " + path] = (
                    operation["operationId"],
                    digest([entry.get("parameters"), operation]),
                )
    compare(expected, actual, "operation")
    actual = {
        "document": digest(
            {k: v for k, v in doc.items() if k not in ("paths", "components")}
        )
    }
    for category, items in doc["components"].items():
        for key, value in items.items():
            actual[category + "/" + key] = digest(value)
    expected = {
        key: sha
        for sha, key in (
            line.split()
            for line in (HERE / "components.sha256").read_text().splitlines()
        )
    }
    compare(expected, actual, "component")


def ownership(spec):
    expected = {}
    for line in (HERE / "baseline.tsv").read_text().splitlines():
        if line.startswith("#"):
            continue
        method, path, oid, domain, biz, opened, creds, scopes, _ = line.split("\t")
        group = {
            ("true", "true"): "shared",
            ("true", "false"): "business",
            ("false", "true"): "openapi",
            ("false", "false"): "agent",
        }[biz, opened]
        expected[oid] = method, path, domain, group, creds, scopes
    lines = [
        "operationId\tmethod\tpath\towner\taudience\tcredentials\tscopeSets\tsource\twireRPC\tinput\toutput"
    ]
    layout = json.loads((HERE / "layout.json").read_text())
    names = {}
    seen = set()
    for file, svc, m, rule, opt in spec.methods:
        method, path, domain, group, creds, scopes = expected[opt.id]
        prefix = {
            "shared": "openapi/" + domain,
            "business": "business/" + domain,
            "openapi": "openapi/oauth",
            "agent": "business/support/agent/identity",
        }[group]
        if (
            opt.id in seen
            or not file.name.startswith(prefix + "/v1/")
            or file.package != f"aster.{domain}.v1"
            or getattr(rule, method.lower()) != path
        ):
            raise ValueError("route or audience mismatch: " + opt.id)
        seen.add(opt.id)
        wire = layout[f"api/{domain}/v1/{Path(file.name).name}"]["service"]
        rpc = f"/{file.package}.{wire}/{m.name}"
        names[f"/{file.package}.{svc.name}/{m.name}"] = rpc
        lines.append(
            "\t".join(
                [
                    opt.id,
                    method,
                    path,
                    domain,
                    group,
                    creds,
                    scopes,
                    file.name,
                    rpc,
                    m.input_type,
                    m.output_type,
                ]
            )
        )
    if seen != set(expected):
        raise ValueError("incomplete route inventory")
    return "\n".join(lines) + "\n", names


def operations(out, names):
    # Preserve original operation names in Kratos HTTP clients and middleware.
    for path in out.rglob("*_http.pb.go"):
        text = path.read_text()
        for view, wire in names.items():
            if view != wire:
                text = text.replace('"' + view + '"', '"' + wire + '"')
        path.write_text(text)


def build(work, out, args):
    if run("protoc", "--version") != "libprotoc 36.1":
        raise ValueError("protoc 36.1 required")
    kratos = json.loads(
        run("go", "mod", "download", "-json", "github.com/go-kratos/kratos/v3")
    )["Dir"]
    protoc = ["protoc", "-I.", "-I" + kratos + "/third_party"]
    sources = sorted(
        p for d in ("business", "openapi") for p in Path(d).rglob("*.proto")
    )
    run(
        *protoc,
        f"--python_out={work}",
        "openapi/common/v1/options.proto",
        "google/api/annotations.proto",
        "google/api/http.proto",
    )
    sys.path.insert(0, str(work))
    from google.api import annotations_pb2
    from openapi.common.v1 import options_pb2

    def compile(root, inputs, *flags):
        path = work / "files.bin"
        run(*protoc, *flags, f"--descriptor_set_out={path}", *inputs, cwd=root)
        return descriptor_pb2.FileDescriptorSet.FromString(path.read_bytes()).file

    plugins = []
    for name in ("go", "go-http"):
        tool = "protoc-gen-" + name
        plugins.extend(
            [
                f"--plugin={tool}=" + run("go", "tool", "-n", tool),
                f"--{name}_out=paths=source_relative:{out}",
            ]
        )
    if args.surface:
        closure = compile(
            ROOT, sorted(Path(args.surface).glob("*/v1/*.proto")), "--include_imports"
        )
        selected = [f.name for f in closure if not f.name.startswith("google/")]
        if any(
            k.startswith("business/support/")
            or (args.surface == "openapi" and k.startswith("business/"))
            or (args.surface == "business" and k.startswith("openapi/oauth/"))
            for k in selected
        ):
            raise ValueError("foreign surface dependency")
        files = compile(ROOT, sorted(selected), *plugins)
        # The prefixes distinguish complementary HTTP services in the same PB namespace.
        names = {}
        for file in files:
            for service in file.service:
                wire = service.name.removeprefix("Business").removeprefix("OAuth")
                for method in service.method:
                    names[f"/{file.package}.{service.name}/{method.name}"] = (
                        f"/{file.package}.{wire}/{method.name}"
                    )
        operations(out, names)
        return
    files = compile(ROOT, sources, *plugins)
    tool = "protoc-gen-go-grpc"
    run(
        *protoc,
        f"--plugin={tool}=" + run("go", "tool", "-n", tool),
        f"--go-grpc_out=paths=source_relative:{out}",
        "business/support/identity/v1/identity.proto",
    )
    # Check actual transitive imports, including public re-exports.
    for root in ("business", "openapi"):
        closure = compile(
            ROOT, sorted(Path(root).glob("*/v1/*.proto")), "--include_imports"
        )
        for f in closure:
            if f.name.startswith(("google/", "openapi/common/")):
                continue
            if (
                f.name.startswith("business/support/")
                or (root == "openapi" and not f.name.startswith("openapi/"))
                or (root == "business" and f.name.startswith("openapi/oauth/"))
            ):
                raise ValueError(f"foreign import in {root}: {f.name}")
        count = sum(len(s.method) for f in closure for s in f.service)
        if count != {"business": 429, "openapi": 109}[root]:
            raise ValueError(f"{root}: {count}")
        print(root, count)
    spec = Contract(files, options_pb2, annotations_pb2)
    inventory, names = ownership(spec)
    (out / "ownership.tsv").write_text(inventory)
    operations(out, names)
    check_baseline(spec.render())
    export = work / "server"
    assemble(sources, export)
    original = compile(
        export, sorted(p.relative_to(export) for p in export.rglob("*.proto"))
    )
    compare(load_lock(HERE / "descriptors.sha256"), hashes(original), "wire")
    lock = HERE / "surfaces.sha256"
    if args.lock:
        lock.write_text(
            "".join(f"{sha}  {k}\n" for k, sha in sorted(hashes(files).items()))
        )
    else:
        compare(load_lock(lock), hashes(files), "surface")
    if args.export:
        import shutil

        shutil.copytree(export, args.export)


def main():
    os.chdir(ROOT)
    parser = argparse.ArgumentParser()
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--lock", action="store_true")
    parser.add_argument("--surface", choices=("business", "openapi"))
    parser.add_argument("--export", type=Path)
    args = parser.parse_args()
    if args.check and args.lock:
        parser.error("checks cannot update locks")
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        out = work / "generated"
        out.mkdir()
        build(work, out, args)
        generated = {p.relative_to(out) for p in out.rglob("*") if p.is_file()}
        existing = {p for p in Path(".").rglob("*.pb.go")}
        if not args.surface and existing - generated:
            raise ValueError(f"unexpected outputs: {existing - generated}")
        for path in sorted(generated):
            if args.check:
                if not path.exists() or path.read_bytes() != (out / path).read_bytes():
                    raise ValueError("missing or stale " + str(path))
            else:
                path.write_bytes((out / path).read_bytes())


if __name__ == "__main__":
    main()
