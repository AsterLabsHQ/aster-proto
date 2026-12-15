"""Reassemble the original service and file layout for existing consumers.

Protobuf does not support partial services. Keep the original order as release
metadata only. Source declarations are compiled independently before export.
"""

import json
import re
import shutil
from pathlib import Path

MODULE = "github.com/AsterLabsHQ/aster-proto/"
SERVER = "github.com/AsterLabsHQ/aster-server/api/"


def assemble(sources, output):
    api = output / "api"
    shutil.copytree("annotations", api / "openapi")
    layout = json.loads(Path("tools/layout.json").read_text())
    parts = {}
    for source in sources:
        text = source.read_text()
        if source == Path("openapi/common/v1/options.proto"):
            continue  # public import only
        if source == Path("common/v1/options.proto"):
            path = api / source
            path.parent.mkdir(exist_ok=True, parents=True)
            path.write_text(text.replace(MODULE, SERVER))
            continue
        if source.name == "identity.proto":
            path = api.joinpath(*source.parts[-3:])
            path.parent.mkdir(exist_ok=True, parents=True)
            path.write_text(
                text.replace(MODULE + "/".join(source.parts[:-3]) + "/", SERVER)
            )
            continue
        domain = re.search(r"^package aster\.(\w+)\.v1;", text, re.MULTILINE)[1]
        key = f"api/{domain}/v1/{source.name}"
        spec = layout[key]
        declarations = parts.setdefault(
            key, {"methods": {}, "messages": {}, "rules": []}
        )
        declarations["rules"].extend(re.findall(r"(?m)^option \(.*$", text))
        for label, pattern in [
            ("methods", r"^  rpc (\w+)\(.*?^  \}"),
            ("messages", r"^message (\w+) \{(?:\}|.*?^\})"),
        ]:
            for match in re.finditer(pattern, text, re.DOTALL | re.MULTILINE):
                if match[1] not in spec[label] or match[1] in declarations[label]:
                    raise ValueError(f"unexpected declaration {source}:{match[1]}")
                declarations[label][match[1]] = match[0]
    for key, spec in layout.items():
        domain = key.split("/")[1]
        declarations = parts[key]
        lines = ['syntax = "proto3";', "", f"package aster.{domain}.v1;", ""]
        lines.extend(f'import "{dep}";' for dep in spec["imports"])
        lines.extend(["", f'option go_package = "{SERVER}{domain}/v1;{domain}v1";'])
        for rule in declarations["rules"]:
            lines.extend(["", rule])
        if spec["service"]:
            lines.extend(["", "service " + spec["service"] + " {"])
            lines.extend(declarations["methods"][name] for name in spec["methods"])
            lines.append("}")
        for name in spec["messages"]:
            lines.extend(["", declarations["messages"][name]])
        path = output / key
        path.parent.mkdir(exist_ok=True, parents=True)
        path.write_text("\n".join(lines) + "\n")
