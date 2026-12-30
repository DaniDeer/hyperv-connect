"""Strict, versioned development milestone contracts."""

import json
import re
import unicodedata
from pathlib import Path


MAX_MANIFEST_BYTES = 65536
MAX_FILES = 256
MAX_SUITES = 16
MAX_TESTS = 128
MAX_REPETITIONS = 100

MANIFEST_FIELDS = {
    "schemaVersion",
    "id",
    "baseline",
    "commitMessage",
    "repetitions",
    "files",
    "suites",
}

FILE_FIELDS = {"path", "operation", "role"}
SUITE_FIELDS = {"package", "red", "controls", "boundary"}

FILE_ROLES = {
    "implementation",
    "regression",
    "boundary",
    "documentation",
}

REQUIRED_ROLES = {
    "implementation",
    "regression",
    "boundary",
}


class ContractError(ValueError):
    """Invalid development milestone contract."""


def _require(condition, message):
    if not condition:
        raise ContractError(message)


def _unique_object(pairs):
    result = {}

    for key, value in pairs:
        _require(key not in result, "Duplicate JSON object key")
        result[key] = value

    return result


def _reject_constant(_value):
    raise ContractError("Non-finite JSON value")


def _fields(value, expected, message):
    _require(
        isinstance(value, dict) and set(value) == expected,
        message,
    )


def _matches(value, pattern):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def _valid_path(value):
    if not isinstance(value, str) or not 1 <= len(value) <= 512:
        return False

    parts = value.split("/")

    return all(
        _matches(part, r"[A-Za-z0-9_.-]+")
        and part.casefold() not in {".", "..", ".git"}
        and not part.startswith("-")
        for part in parts
    )


def _valid_package(value):
    return (
        isinstance(value, str)
        and value.startswith("./")
        and "..." not in value
        and _valid_path(value[2:])
    )


def _valid_commit_message(value):
    return (
        isinstance(value, str)
        and 1 <= len(value) <= 160
        and value == value.strip()
        and all(
            not unicodedata.category(char).startswith("C")
            for char in value
        )
    )


def _validate_common(value):
    _fields(value, MANIFEST_FIELDS, "Invalid manifest fields")

    _require(
        type(value["schemaVersion"]) is int
        and value["schemaVersion"] == 1,
        "Unsupported manifest schema",
    )

    _require(
        _matches(value["id"], r"[a-z0-9][a-z0-9-]{0,63}"),
        "Invalid milestone identity",
    )

    _require(
        _matches(value["baseline"], r"[0-9a-f]{40}"),
        "Invalid baseline revision",
    )

    _require(
        _valid_commit_message(value["commitMessage"]),
        "Invalid commit message",
    )

    _require(
        type(value["repetitions"]) is int
        and 1 <= value["repetitions"] <= MAX_REPETITIONS,
        "Invalid repetition count",
    )


def _validate_files(files):
    _require(
        isinstance(files, list) and 1 <= len(files) <= MAX_FILES,
        "Invalid file declarations",
    )

    paths = set()
    roles = set()
    test_roles = {}

    for entry in files:
        _fields(entry, FILE_FIELDS, "Invalid file fields")

        path = entry["path"]
        operation = entry["operation"]
        role = entry["role"]

        _require(_valid_path(path), "Invalid repository path")

        _require(
            isinstance(operation, str)
            and operation in {"add", "modify"},
            "Invalid file operation",
        )

        _require(
            isinstance(role, str) and role in FILE_ROLES,
            "Invalid file role",
        )

        identity = path.casefold()

        _require(identity not in paths, "Duplicate repository path")

        paths.add(identity)
        roles.add(role)

        if role in {"regression", "boundary"}:
            _require(
                path.endswith("_test.go"),
                "Invalid Go test file",
            )

            package = "./" + path.rpartition("/")[0]

            test_roles.setdefault(package, set()).add(role)

    _require(
        REQUIRED_ROLES <= roles,
        "Missing required file roles",
    )

    return test_roles


def _validate_test_names(names, required, selected):
    _require(
        isinstance(names, list)
        and (1 if required else 0) <= len(names) <= MAX_TESTS,
        "Invalid test selection",
    )

    for name in names:
        _require(
            _matches(name, r"Test[A-Z_0-9][A-Za-z0-9_]*"),
            "Invalid Go test name",
        )

        _require(name not in selected, "Duplicate Go test selection")

        selected.add(name)


def _validate_suites(suites, test_roles):
    _require(
        isinstance(suites, list) and 1 <= len(suites) <= MAX_SUITES,
        "Invalid test suites",
    )

    packages = set()

    for suite in suites:
        _fields(suite, SUITE_FIELDS, "Invalid suite fields")

        package = suite["package"]

        _require(_valid_package(package), "Invalid Go package")
        _require(package not in packages, "Duplicate Go package")

        packages.add(package)

        selected = set()

        _validate_test_names(suite["red"], True, selected)
        _validate_test_names(suite["controls"], False, selected)
        _validate_test_names(suite["boundary"], True, selected)

        _require(
            test_roles.get(package) == {"regression", "boundary"},
            "Incomplete package test file ownership",
        )

    _require(
        packages == set(test_roles),
        "Test file outside declared suites",
    )


def load_manifest(path):
    """Acquire and validate a bounded milestone manifest."""
    try:
        with Path(path).open("rb") as stream:
            payload = stream.read(MAX_MANIFEST_BYTES + 1)

        _require(
            len(payload) <= MAX_MANIFEST_BYTES,
            "Manifest exceeds size limit",
        )

        value = json.loads(
            payload.decode("utf-8"),
            object_pairs_hook=_unique_object,
            parse_constant=_reject_constant,
        )

    except ContractError:
        raise

    except (OSError, ValueError, RecursionError) as error:
        raise ContractError("Cannot acquire milestone manifest") from error

    _validate_common(value)

    test_roles = _validate_files(value["files"])

    _validate_suites(value["suites"], test_roles)

    return value
