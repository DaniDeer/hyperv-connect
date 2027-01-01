"""Runtime input acquisition for local test qualification caching."""

import hashlib
import json
import os
import platform
import re
import shutil
import stat
import subprocess
import tempfile
from pathlib import Path

from .inputs import fingerprint
from tools.development_support.repository import RepositoryError, _repository


TEMPORARY_VARIABLES = frozenset({
    "NIX_BUILD_TOP",
    "TEMP",
    "TEMPDIR",
    "TMP",
    "TMPDIR",
})

REQUIRED_TOOLS = frozenset({
    "go",
    "git",
    "bash",
    "cc",
    "cxx",
})


def _identity(value):
    encoded = json.dumps(
        value,
        sort_keys=True,
        separators=(",", ":"),
        ensure_ascii=True,
        allow_nan=False,
    ).encode("utf-8")

    return hashlib.sha256(encoded).hexdigest()


def _json_command(root, environment, arguments):
    result = subprocess.run(
        arguments,
        cwd=root,
        env=environment,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        check=True,
        timeout=30,
    )

    return json.loads(result.stdout)


def _tool_identity(environment, name):
    if not isinstance(name, str) or not name:
        raise ValueError("Missing executable identity")

    if any(character.isspace() for character in name):
        raise ValueError("Unsupported executable command")

    selected = shutil.which(
        name,
        path=environment.get("PATH"),
    )

    if selected is None:
        raise ValueError("Executable unavailable")

    executable = Path(selected).resolve(strict=True)

    if not executable.is_file():
        raise ValueError("Invalid executable")

    with executable.open("rb") as stream:
        digest = hashlib.file_digest(
            stream,
            "sha256",
        ).hexdigest()

    return _identity({
        "path": str(executable),
        "sha256": digest,
    })


def _temporary_context(environment):
    selected = (
        environment.get("TMPDIR")
        or environment.get("TEMP")
        or environment.get("TMP")
        or tempfile.gettempdir()
    )

    path = Path(selected).resolve(strict=True)
    metadata = path.stat()

    if not stat.S_ISDIR(metadata.st_mode):
        raise ValueError("Invalid temporary directory")

    filesystem = os.statvfs(path)

    names = sorted(
        TEMPORARY_VARIABLES & environment.keys()
    )

    normalized = []

    anchor = path

    if (
        "NIX_BUILD_TOP" in names
        and all(
            environment[name] == selected
            for name in names
        )
        and re.fullmatch(
            r"nix-shell[.-][A-Za-z0-9._-]+",
            path.name,
        )
    ):
        while re.fullmatch(
            r"nix-shell[.-][A-Za-z0-9._-]+",
            anchor.name,
        ):
            anchor = anchor.parent

        normalized = names

    identity = _identity({
        "location": str(anchor),
        "device": metadata.st_dev,
        "mode": stat.S_IMODE(metadata.st_mode),
        "uid": metadata.st_uid,
        "gid": metadata.st_gid,
        "blockSize": filesystem.f_bsize,
        "fragmentSize": filesystem.f_frsize,
        "filesystemFlags": filesystem.f_flag,
        "nameLimit": filesystem.f_namemax,
    })

    return identity, normalized


def _platform_identity():
    return _identity({
        "uname": tuple(platform.uname()),
        "uid": os.getuid(),
        "gid": os.getgid(),
        "effectiveUID": os.geteuid(),
        "effectiveGID": os.getegid(),
        "groups": sorted(os.getgroups()),
        "cpuCount": os.cpu_count(),
    })


def _snapshot_runtime(root, environment):
    go = _json_command(
        root,
        environment,
        ["go", "env", "-json"],
    )

    modules = _json_command(
        root,
        environment,
        ["go", "mod", "edit", "-json"],
    )

    tools = {
        key: _tool_identity(environment, executable)
        for key, executable in {
            "go": "go",
            "git": "git",
            "bash": "bash",
            "cc": go.get("CC"),
            "cxx": go.get("CXX"),
        }.items()
    }

    temporary, variables = _temporary_context(environment)

    platform_identity = _platform_identity()

    return {
        "go": go,
        "modules": modules,
        "tools": tools,
        "platform": platform_identity,
        "temporary": temporary,
        "temporaryVariables": variables,
    }


def _valid_go_settings(root, go):
    if not isinstance(go, dict):
        return False

    return (
        bool(go.get("GOVERSION"))
        and go.get("GOOS") == "linux"
        and go.get("GOHOSTOS") == "linux"
        and go.get("GOARCH") in ("amd64", "arm64")
        and go.get("GOARCH") == go.get("GOHOSTARCH")
        and go.get("CGO_ENABLED") == "1"
        and go.get("GOTOOLCHAIN") == "local"
        and go.get("GOMOD") == str(root / "go.mod")
        and go.get("GOWORK") in ("", "off")
        and go.get("GOFLAGS") == ""
        and go.get("GOCACHEPROG", "") == ""
    )


def _valid_modules(modules):
    if not isinstance(modules, dict):
        return False

    replacements = modules.get("Replace")

    if replacements is None:
        return True

    if not isinstance(replacements, list):
        return False

    for replacement in replacements:
        if not isinstance(replacement, dict):
            return False

        target = replacement.get("New")

        if not isinstance(target, dict):
            return False

        version = target.get("Version")

        if not isinstance(version, str) or not version:
            return False

    return True


def _valid_tools(tools):
    return (
        isinstance(tools, dict)
        and REQUIRED_TOOLS <= tools.keys()
        and all(
            isinstance(identity, str) and bool(identity)
            for identity in tools.values()
        )
    )


def _normalized_environment(environment, context):
    values = dict(environment)

    normalized = context.get("temporaryVariables", [])

    if not isinstance(normalized, list):
        raise ValueError("Invalid temporary variable selection")

    if normalized:
        expected = TEMPORARY_VARIABLES & values.keys()

        if (
            set(normalized) != expected
            or len(normalized) != len(expected)
            or "NIX_BUILD_TOP" not in expected
        ):
            raise ValueError("Incomplete temporary variable selection")

        selected = {
            values[name]
            for name in normalized
        }

        if len(selected) != 1:
            raise ValueError("Inconsistent temporary paths")

        for name in normalized:
            values[name] = context["temporary"]

    return values


def _normalized_go_settings(go, environment):
    settings = dict(go)

    flags = settings.get("GOGCCFLAGS")

    if flags is None:
        return settings

    if not isinstance(flags, str):
        raise ValueError("Invalid Go compiler flags")

    temporary = Path(
        go.get("GOTMPDIR")
        or environment.get("TMPDIR")
        or environment.get("TEMP")
        or environment.get("TMP")
        or tempfile.gettempdir()
    ).resolve()

    def normalize(match):
        source = Path(match.group(2))

        if (
            source.parent.resolve() == temporary
            and re.fullmatch(r"go-build[0-9]+", source.name)
        ):
            return (
                match.group(1)
                + "<go-temporary-workdir>"
                + match.group(3)
            )

        return match.group(0)

    settings["GOGCCFLAGS"] = re.sub(
        r"(?<!\S)(-f(?:file|debug)-prefix-map=)"
        r"([^\s]+)(=/tmp/go-build)(?!\S)",
        normalize,
        flags,
    )

    return settings


def runtime_fingerprint(
    root,
    *,
    environment=None,
    snapshot=None,
):
    """Acquire a cache key for the effective development environment."""
    if environment is None:
        environment = dict(os.environ)

    if snapshot is None:
        snapshot = _snapshot_runtime

    try:
        root = _repository(root)

        context = snapshot(root, environment)

        if not isinstance(context, dict):
            return None

        if not (
            _valid_go_settings(root, context.get("go"))
            and _valid_modules(context.get("modules"))
            and _valid_tools(context.get("tools"))
            and isinstance(context.get("platform"), str)
            and bool(context["platform"])
            and isinstance(context.get("temporary"), str)
            and bool(context["temporary"])
        ):
            return None

        context = dict(context)
        context["go"] = _normalized_go_settings(
            context["go"],
            environment,
        )

        toolchain = {
            "go": _identity(context["go"]),
            "compiler": _identity(context["tools"]),
            "platform": context["platform"],
            "runtime": _identity(context),
        }

        return fingerprint(
            root,
            _normalized_environment(environment, context),
            toolchain,
        )

    except (
        RepositoryError,
        OSError,
        UnicodeError,
        ValueError,
        TypeError,
        subprocess.SubprocessError,
    ):
        return None
