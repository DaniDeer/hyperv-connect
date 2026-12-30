"""Strict path and JSON primitives."""

import re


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
