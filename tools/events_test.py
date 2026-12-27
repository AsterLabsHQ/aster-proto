"""Exercise the event gates in disposable modules."""

import shutil
import tempfile
import unittest
from pathlib import Path

from events import ROOT, check_imports, generate, sources
from verify import run


def fixture(root, fields):
    path = root / "sample/v1/fact.proto"
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(
        'syntax = "proto3";\n'
        "package sample.v1;\n"
        'option go_package = "example.org/events/sample/v1;samplev1";\n'
        f"message Fact {{ {fields} }}\n"
    )
    return path


class EventTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.work = Path(tmp.name).resolve()
        self.root = self.work / "events"
        self.root.mkdir()
        shutil.copyfile(ROOT / "events/buf.yaml", self.root / "buf.yaml")

    def test_evolution(self):
        path = fixture(self.root, "string type_id = 1;")
        enum = path.with_name("origin.proto")
        enum.write_text(
            'syntax = "proto3"; package sample.v1; '
            "enum Origin { ORIGIN_UNSPECIFIED = 0; }"
        )
        base = self.work / "base"
        shutil.copytree(self.root, base)
        breaking = ("buf", "breaking", "--against", str(base), "--error-format=json")
        for fields in ("string owner_id = 1;", ""):
            with self.subTest(fields=fields):
                fixture(self.root, fields)
                run(self.root, *breaking, error="FIELD_")
        enum.write_text(enum.read_text().replace("}", "ORIGIN_IMPORT = 1; }"))
        fixture(self.root, 'reserved 1; reserved "type_id"; optional Origin origin = 2;')
        path.write_text(
            path.read_text().replace(
                "option go_package",
                'import "sample/v1/origin.proto";\noption go_package',
            )
        )
        run(self.root, *breaking)

    def test_http_imports(self):
        # Make the dependency resolvable so rejection must come from the gate.
        for domain in ("common", "business", "openapi"):
            with self.subTest(domain=domain):
                dep = self.root / domain / "v1/http.proto"
                dep.parent.mkdir(parents=True)
                dep.write_text(f'syntax = "proto3"; package {domain}.v1;')
                path = fixture(self.root, "")
                path.write_text(
                    path.read_text().replace(
                        "option go_package",
                        f'import public "{domain}/v1/http.proto";\noption go_package',
                    )
                )
                with self.assertRaisesRegex(ValueError, f"foreign import .*: {domain}/"):
                    check_imports(self.root, sources(self.root), self.work)

    def test_bindings(self):
        path = fixture(self.root, "string type_id = 1;")
        with self.assertRaisesRegex(ValueError, "missing or stale"):
            generate(self.root, check=True)
        generate(self.root, check=False)
        generate(self.root, check=True)
        binding = path.with_suffix(".pb.go")
        extra = binding.with_name("extra.pb.go")
        shutil.copyfile(binding, extra)
        with self.assertRaisesRegex(ValueError, "unexpected event bindings"):
            generate(self.root, check=True)
        extra.unlink()
        fixture(self.root, "string type_id = 1; optional string owner_id = 2;")
        with self.assertRaisesRegex(ValueError, "missing or stale"):
            generate(self.root, check=True)


if __name__ == "__main__":
    unittest.main()
