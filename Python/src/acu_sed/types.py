from __future__ import annotations

from typing import Any, Dict, Mapping, MutableMapping

JsonScalar = str | int | float | bool | None
JsonValue = JsonScalar | list["JsonValue"] | Dict[str, "JsonValue"]
JsonDict = Dict[str, JsonValue]


def require_keys(d: Mapping[str, Any], keys: set[str]) -> None:
    missing = [k for k in keys if k not in d]
    if missing:
        raise KeyError(f"Missing required keys: {missing}")


def set_if_absent(target: MutableMapping[str, Any], key: str, value: Any) -> None:
    if key not in target:
        target[key] = value
