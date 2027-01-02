"""Reuse atomic gate storage for independently validated race results."""

from tools.development_support.race_evidence import (
    validate_race_package_log,
)

from .gate_storage import load_gate_success, store_gate_success


NAMESPACE = "race-packages"


def store_package_success(root, package, key, log, exit_code):
    """Persist only successful complete package evidence."""
    if type(exit_code) is not int or exit_code != 0:
        return False

    if not validate_race_package_log(package, log):
        return False

    return store_gate_success(root, NAMESPACE, key, log, exit_code)


def load_package_success(root, package, key):
    """Revalidate package evidence independently on every acquisition."""
    record = load_gate_success(root, NAMESPACE, key)

    if record is None:
        return None

    if not validate_race_package_log(package, record.log):
        return None

    return record
