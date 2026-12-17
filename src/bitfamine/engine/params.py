"""Validation helpers for action parameters, which arrive straight from player input."""

from collections.abc import Iterable
from typing import Any

from bitfamine.engine.model import Company


class ActionRejected(Exception):
    """The action is refused; the message is a machine-readable reason code."""


def int_param(params: dict[str, Any], key: str, low: int, high: int) -> int:
    value = params.get(key)
    if not isinstance(value, int) or isinstance(value, bool) or not low <= value <= high:
        raise ActionRejected(f"invalid_{key}")
    return value


def choice_param(params: dict[str, Any], key: str, choices: Iterable[str]) -> str:
    value = params.get(key)
    if not isinstance(value, str) or value not in tuple(choices):
        raise ActionRejected(f"invalid_{key}")
    return value


def pay(company: Company, amount: int) -> None:
    if company.capital < amount:
        raise ActionRejected("not_enough_capital")
    company.capital -= amount
