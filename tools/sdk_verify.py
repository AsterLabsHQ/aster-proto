"""Run real external consumers and compare outgoing calls with ownership.tsv."""

import argparse
import csv
import hashlib
import json
import re
import subprocess
import tempfile
from pathlib import Path

from export import MODULE
from sdk import SDKS, SUFFIXES
from surfaces import COUNTS

ROOT = Path.cwd()


def run(root, *args):
    return subprocess.check_output(args, cwd=root, text=True).strip()


def check_dependencies(pkg, deps, forbidden=()):
    for dep in deps.splitlines():
        if any(
            dep.startswith(MODULE + prefix)
            for prefix in (*forbidden, "business/support/", "events/")
        ):
            raise ValueError(f"{pkg} leaked dependency: {dep}")


def consumer(pkg, source, forbidden=()):
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        (root / "go.mod").write_text(
            f"module {MODULE[:-1]}-consumer/{pkg}-external\n\ngo 1.26.12\n"
            f"require {MODULE[:-1]} v0.0.0\nreplace {MODULE[:-1]} => {ROOT}\n"
        )
        (root / "main.go").write_text(source)
        deps = run(root, "go", "list", "-mod=mod", "-deps", ".")
        check_dependencies(pkg, deps, forbidden)
        return run(root, "go", "run", "-mod=readonly", ".")


def exercise(side, sdk, opposite):
    pkg = "biz" if side == "business" else "open"
    forbidden = (opposite + "/", SDKS[opposite])
    print(pkg, consumer(pkg, Path(f"examples/{pkg}/main.go").read_text(), forbidden))
    template = Path("tools/bindings.go.tmpl").read_text()
    imports = {f'gateway "{MODULE}{sdk}"'}
    calls = []
    for path in sorted(Path(sdk).rglob("*_http.pb.go")):
        domain = path.parts[1]
        imports.add(f'{domain} "{MODULE}{path.parent}"')
        for service in re.findall(
            r"^func New(\w+)HTTPClient\(", path.read_text(), re.MULTILINE
        ):
            calls.append(
                f"test({domain}.New{service}HTTPClient(client), {domain}.New{service}Client(cc))"
            )
    source = (
        template.replace("// IMPORTS", "\n".join(sorted(imports)))
        .replace("// CONSTRUCTORS", "\n".join(calls))
        .replace("EXPECTED", str(COUNTS[side]))
    )
    measured = json.loads(consumer(pkg, source, forbidden))
    expected = {}
    rows = []
    with open("ownership.tsv") as stream:
        for row in csv.DictReader(stream, delimiter="\t"):
            if row["audience"] not in (side, "shared"):
                continue
            wire = row["wireRPC"]
            name = wire.split("/")[-1]
            expected[name] = {
                "Name": name,
                "Input": row["input"],
                "Output": row["output"],
                "Verb": row["method"],
                "Path": row["path"],
                "HTTP": wire,
                "GRPC": wire,
            }
            # Go's %q prints nested scope slices with spaces, not commas.
            # Keep both group and member order while exporting JSON for TSV.
            raw = row["scopeSets"]
            normalized = re.sub(r'(?<=["\]]) +(?=["\[])', ",", raw)
            row["scopeSets"] = json.dumps(json.loads(normalized), separators=(",", ":"))
            if row["scopeSets"].replace(",", " ") != raw:
                raise ValueError(f"scope order changed for {name}")
            rows.append(dict(sdk=sdk, **row, **measured[name]))
    if measured != expected or len(expected) != COUNTS[side]:
        errors = [
            k
            for k in expected.keys() | measured.keys()
            if expected.get(k) != measured.get(k)
        ]
        raise ValueError(f"{sdk}: unexpected bindings {errors}")
    print(
        sdk,
        len(calls),
        "service clients,",
        len(expected),
        "HTTP and gRPC pairs matched",
    )
    return rows


def verify(report):
    rows = []
    for side, sdk in SDKS.items():
        # Include packages that none of the example consumers import.
        deps = run(ROOT, "go", "list", "-mod=readonly", "-deps", f"./{sdk}/...")
        check_dependencies(sdk, deps)
        rows.extend(exercise(side, sdk, next(k for k in SDKS if k != side)))
    print("joint", consumer("both", Path("examples/both/main.go").read_text()))
    if report:
        report.mkdir(parents=True, exist_ok=True)
        with (report / "operations.tsv").open("w") as stream:
            writer = csv.DictWriter(
                stream, fieldnames=rows[0], delimiter="\t", lineterminator="\n"
            )
            writer.writeheader()
            writer.writerows(rows)
        with (report / "files.tsv").open("w") as stream:
            stream.write("kind\tpath\tsha256\n")
            for sdk in SDKS.values():
                for path in sorted(Path(sdk).rglob("*.go")):
                    kind = next(s for s in SUFFIXES if path.name.endswith(s))
                    stream.write(
                        f"{kind}\t{path}\t{hashlib.sha256(path.read_bytes()).hexdigest()}\n"
                    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--report", type=Path)
    verify(parser.parse_args().report)
