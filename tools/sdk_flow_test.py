"""Offline exercise of the actual Actions writer against atomic, local Git refs."""

import base64
import contextlib
import hashlib
import json
import os
import re
import shutil
import subprocess
import tempfile
from pathlib import Path
from unittest.mock import patch

import yaml
from export import assemble
from generate import hashes, load_lock, load_options
from google.protobuf.descriptor_pb2 import FileDescriptorSet
from sdk import SDKS, SUFFIXES, managed
from surfaces import COUNTS

REPO = "AsterLabsHQ/aster-proto"
WORKFLOW = Path(".github/workflows/go-sdk.yml")
BIZ, OPEN = SDKS.values()


def git(*args, data=None, check=True):
    proc = subprocess.run(["git", *args], input=data, capture_output=True, check=False)
    if check and proc.returncode:
        raise RuntimeError(proc.stderr.decode())
    return proc.stdout.decode().strip()


def verify_workflow():
    doc = yaml.safe_load(WORKFLOW.read_text())
    assert doc["on"] == {"push": {"branches": ["**"]}, "pull_request": None}
    assert doc["permissions"] == {"contents": "read"}
    build = doc["jobs"]["generate"]
    sync = doc["jobs"]["synchronize"]
    assert "permissions" not in build and "GH_TOKEN" not in str(build)
    assert build["steps"][0]["with"] == {
        "ref": "${{ github.sha }}",
        "persist-credentials": False,
    }
    assert sync["permissions"] == {"contents": "write"} and sync["needs"] == "generate"
    assert (
        "github.event_name == 'push'" in sync["if"]
        and "!github.event.deleted" in sync["if"]
    )
    assert "github.event.after == github.sha" in sync["if"]
    assert "checkout" not in str(sync) and "github.token" in str(sync)
    for job in [build, sync]:
        for step in job["steps"]:
            if "uses" in step:
                assert re.fullmatch(r"actions/[a-z-]+@[a-f0-9]{40}", step["uses"])
    writer = (
        sync["steps"][-1]["run"].split("<<'PY'\n")[1].rsplit("\nsynchronize()", 1)[0]
    )
    scope = {}
    exec(compile(writer, str(WORKFLOW), "exec"), scope)  # noqa: S102 - exercise the checked-in writer locally
    return scope


def commit(message):
    git("add", "-A")
    git("commit", "-qm", message)
    return git("rev-parse", "HEAD")


def snapshot():
    return {
        str(p): base64.b64encode(p.read_bytes()).decode()
        for p in [*managed(), Path("ownership.tsv")]
    }


def generate():
    proc = subprocess.run(["make", "sdk"], check=False, capture_output=True)
    if proc.returncode:
        raise RuntimeError(proc.stderr.decode())
    return snapshot()


def simulate(
    scope,
    tmp,
    branch,
    sha,
    files,
    *,
    race=False,
    wrong_ref=False,
    corrupt=False,
    **overrides,
):
    """Only network I/O is stubbed. The workflow validates and computes the diff."""
    ref = "refs/heads/" + branch
    event = {
        "repository": {"full_name": REPO, "fork": False},
        "after": sha,
        "ref": ref,
        "deleted": False,
    }
    event.update(overrides)
    (tmp / "event").write_text(json.dumps(event))
    (tmp / "snapshot/generated.json").write_text(
        json.dumps({"sha": sha, "files": files})
    )
    env = {
        "GITHUB_REPOSITORY": REPO,
        "GITHUB_REF": ref,
        "GITHUB_SHA": sha,
        "GITHUB_EVENT_NAME": "push",
        "GITHUB_EVENT_PATH": str(tmp / "event"),
        "RUNNER_TEMP": str(tmp),
        "GITHUB_API_URL": "fixture",
        "SNAPSHOT_SHA256": "invalid"
        if corrupt
        else hashlib.sha256((tmp / "snapshot/generated.json").read_bytes()).hexdigest(),
    }

    def api(url):
        assert (
            url
            == "fixture/repos/"
            + REPO
            + "/git/trees/"
            + git("rev-parse", sha + "^{tree}")
            + "?recursive=1"
        )
        items = []
        for line in git("ls-tree", "-r", sha).splitlines():
            mode, _kind, oid, path = line.split()
            items.append({"mode": mode, "sha": oid, "path": path})
        return {"tree": items, "truncated": False}

    def graphql(query, **variables):
        if "query(" in query:
            assert variables["ref"] == ref
            tip = git("show-ref", "-s", "--verify", ref, check=False)
            result = (
                {
                    "id": "fixture-id",
                    "prefix": "refs/heads/",
                    "name": "wrong" if wrong_ref else branch,
                    "target": {
                        "oid": tip,
                        "tree": {"oid": git("rev-parse", tip + "^{tree}")},
                    },
                }
                if tip
                else None
            )
            return {"repository": {"ref": result}}
        assert "createCommitOnBranch" in query
        payload = variables["input"]
        assert payload["branch"] == {"id": "fixture-id"}
        assert payload["expectedHeadOid"] == sha
        change = payload["fileChanges"]
        assert change["additions"] or change["deletions"]
        with patch.dict(os.environ, GIT_INDEX_FILE=str(tmp / "index")):
            git("read-tree", sha)
            for entry in change["additions"]:
                blob = git(
                    "hash-object",
                    "-w",
                    "--stdin",
                    data=base64.b64decode(entry["contents"]),
                )
                git(
                    "update-index",
                    "--add",
                    "--cacheinfo",
                    "100644",
                    blob,
                    entry["path"],
                )
            for entry in change["deletions"]:
                git("update-index", "--force-remove", "--", entry["path"])
            tree = git("write-tree")
            assert tree != git("rev-parse", sha + "^{tree}")
            oid = git(
                "commit-tree", tree, "-p", sha, "-m", payload["message"]["headline"]
            )
            if race:
                other = git("commit-tree", tree, "-p", sha, "-m", "concurrent commit")
                git("update-ref", ref, other, sha)
            git("update-ref", ref, oid, payload["expectedHeadOid"])
        return {"createCommitOnBranch": {"commit": {"oid": oid}}}

    with patch.dict(scope, api=api, graphql=graphql), patch.dict(os.environ, env):
        scope["synchronize"]()
    return git("show-ref", "-s", "--verify", ref, check=False)


def reserve_number(src, message):
    # Model an approved, wire-compatible change in this disposable fixture.
    # Keep all HTTP operation/schema gates intact and update only the two
    # affected message descriptor checksums, never the original checkout.
    path = Path(src)
    original = path.read_text()
    token = f"message {message} {{"
    assert token in original
    path.write_text(original.replace(token, token + "\n  reserved 900;", 1))
    dep = json.loads(
        subprocess.check_output(
            ["go", "mod", "download", "-json", "github.com/go-kratos/kratos/v3"]
        )
    )["Dir"]
    sources = sorted(p for d in COUNTS for p in Path(d).rglob("*.proto"))
    with tempfile.TemporaryDirectory() as tmp:
        # Register the custom extensions before deterministic serialization.
        load_options(["protoc", "-I.", f"-I{dep}/third_party"], Path(tmp))
        server = Path(tmp) / "server"
        assemble(sources, server)
        domain = "identity" if path.parts[1] == "oauth" else path.parts[1]
        for root, name, lock in [
            (Path("."), src, "surfaces"),
            (server, f"api/{domain}/v1/{path.name}", "descriptors"),
        ]:
            subprocess.check_output(
                [
                    "protoc",
                    "-I.",
                    f"-I{dep}/third_party",
                    f"--descriptor_set_out={tmp}/fixture.bin",
                    name,
                ],
                cwd=root,
            )
            data = Path(tmp, "fixture.bin").read_bytes()
            sha = hashes(FileDescriptorSet.FromString(data).file)[name]
            dest = Path("tools", lock + ".sha256")
            old = load_lock(dest)[name]
            assert old != sha
            dest.write_text(dest.read_text().replace(old, sha))


def exercise(tmp):
    scope = verify_workflow()
    git("init", "-q", "-b", "master")
    git("config", "user.name", "Fixture")
    git("config", "user.email", "fixture@example.invalid")
    git("config", "commit.gpgsign", "false")
    start = commit("base")
    base = snapshot()
    assert base == generate()
    assert simulate(scope, tmp, "master", start, base) == start
    print("PASS default master, stable generation, no empty commit")

    branch = "feat/with/slashes"
    git("switch", "-qc", branch)
    reserve_number("business/insights/v1/search.proto", "RecordRecentSearchItemRequest")
    obsolete = Path(BIZ, "obsolete.pb.go")
    obsolete.write_text("stale")
    feature = commit("business source")
    business = generate()
    assert not obsolete.exists()
    assert all(
        k.startswith(BIZ + "/") or not k.startswith(OPEN + "/")
        for k, v in business.items()
        if base.get(k) != v
    )
    assert any(k.startswith(BIZ + "/") and base[k] != v for k, v in business.items())
    synced = simulate(scope, tmp, branch, feature, business)
    assert git("rev-parse", synced + "^") == feature
    assert not git("ls-tree", synced, str(obsolete))
    assert simulate(scope, tmp, branch, feature, base) == synced
    assert simulate(scope, tmp, "deleted/topic", feature, business) == ""
    print("PASS scoped business update, obsolete deletion, stale rerun, absent ref")
    # The synthetic ref was advanced by the GraphQL fixture. Match it locally.
    git("read-tree", "--reset", "-u", synced)
    git("switch", "-qc", "main", start)
    reserve_number(
        "openapi/oauth/v1/applications.proto", "IssueApplicationAccessTokenRequest"
    )
    main = commit("open source")
    opened = generate()
    assert not any(k.startswith(BIZ + "/") and base[k] != v for k, v in opened.items())
    assert any(k.startswith(OPEN + "/") and base[k] != v for k, v in opened.items())
    # Leave the generated open files behind on purpose before landing.
    git("restore", "--worktree", ".")
    git("merge", "--no-ff", "-qm", "land feature", branch)
    landed = git("rev-parse", "HEAD")
    assert git("rev-parse", landed + "^") == main
    combined = generate()
    assert combined != business and combined != opened
    assert all(
        v == (business if k.startswith(BIZ + "/") else opened)[k]
        for k, v in combined.items()
        if k.startswith((BIZ + "/", OPEN + "/"))
    )
    updated = simulate(scope, tmp, "main", landed, combined)
    assert git("rev-parse", updated + "^") == landed
    assert simulate(scope, tmp, "main", landed, business) == updated
    git("read-tree", "--reset", "-u", updated)
    assert snapshot() == combined
    print("PASS open-only update, diverged merge, regeneration from landed main SHA")

    reserve_number("common/insights/v1/search.proto", "SuggestSearchRequest")
    shared = commit("common source")
    both = generate()
    for sdk in [BIZ, OPEN]:
        assert any(
            k.startswith(sdk + "/") and combined[k] != v for k, v in both.items()
        )
    assert both == generate()
    git("add", "-A")
    git("commit", "-qm", "regenerate")
    drift = Path(OPEN, "open_client.pb.go")
    drift.write_text("invalid branch artifact")
    old = commit("artifact-only drift")
    assert generate() == both
    assert simulate(scope, tmp, "main", old, both) != old
    print("PASS shared change, byte stability, drift-only writeback")
    git("read-tree", "--reset", "-u", "HEAD")
    for kwargs in [
        {"deleted": True},
        {"ref": "refs/tags/v1"},
        {"repository": {"full_name": REPO, "fork": True}},
    ]:
        try:
            simulate(scope, tmp, "main", old, both, **kwargs)
        except ValueError:
            pass
        else:
            raise AssertionError("untrusted event accepted")
    git("branch", "parallel", shared)
    for side in [BIZ, OPEN]:
        for suffix in SUFFIXES:
            remaining = {
                k: v
                for k, v in both.items()
                if not (
                    k.startswith(side + "/")
                    and next(s for s in SUFFIXES if k.endswith(s)) == suffix
                )
            }
            try:
                simulate(scope, tmp, "parallel", shared, remaining)
            except ValueError:
                pass
            else:
                raise AssertionError("missing file family accepted")
    for files, opts in [
        ({}, {}),
        (both, {"wrong_ref": True}),
        (both, {"corrupt": True}),
        ({k: v for k, v in both.items() if k != "common/v1/models.pb.go"}, {}),
    ]:
        try:
            simulate(scope, tmp, "parallel", shared, files, **opts)
        except ValueError:
            pass
        else:
            raise AssertionError("invalid snapshot or branch accepted")
    print(
        "PASS missing file families, empty and corrupted snapshots, wrong Ref and missing canonical binding"
    )
    for bad in [
        "../escape.pb.go",
        "business/../x.pb.go",
        ".github/workflows/injected.yml",
        "go.mod",
    ]:
        try:
            simulate(scope, tmp, "parallel", shared, {**both, bad: ""})
        except ValueError:
            pass
        else:
            raise AssertionError("unsafe path accepted")
    assert git("rev-parse", "parallel") == shared
    try:
        simulate(scope, tmp, "parallel", shared, both, race=True)
    except RuntimeError as err:
        if "expected" not in str(err):
            raise
    else:
        raise AssertionError("overwrote concurrent ref")
    assert git("log", "-1", "--format=%s", "parallel") == "concurrent commit"
    print("PASS deletion, tag, fork, path traversal and atomic race guards")
    # Replay landing on another ref via both squash and rebase. The writer
    # is driven only by this new tip, independently of its parent count.
    for mode in ("squash", "rebase"):
        git("switch", "-qc", mode, main)
        if mode == "squash":
            git("merge", "--squash", branch)
            tip = commit("squash feature")
        else:
            git("rebase", branch)
            tip = git("rev-parse", "HEAD")
        assert generate() == combined
        result = simulate(scope, tmp, mode, tip, combined)
        assert git("rev-parse", result + "^") == tip
        git("read-tree", "--reset", "-u", result)
        assert snapshot() == combined
        print("PASS", mode, "landing on renamed branch")

    # Force an actual unmerged SDK path, then resolve without taking the
    # version supplied by either of the two branch tips.
    git("switch", "-qc", "conflict")
    drift.write_text("stale topic")
    commit("topic drift")
    git("switch", "-q", "rebase")
    drift.write_text("stale base")
    commit("base drift")
    git("merge", "conflict", check=False)
    assert git("diff", "--name-only", "--diff-filter=U") == str(drift)
    proc = subprocess.run(["make", "resolve-sdk"], check=False, capture_output=True)
    if proc.returncode:
        raise RuntimeError(proc.stderr.decode())
    assert not git("diff", "--name-only", "--diff-filter=U")
    assert snapshot() == combined
    print("PASS regenerate conflicted SDK without choosing a parent")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        (root / "snapshot").mkdir()
        repo = root / "repo"
        for path in git("ls-files", "-z").strip("\0").split("\0"):
            dest = repo / path
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(path, dest)
        with contextlib.chdir(repo):
            exercise(root)
