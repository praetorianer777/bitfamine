"""Turning engine values (cents, item keys, event payloads) into text for players."""

from typing import Any

from bitfamine.engine import balance

_ITEM_LABELS = {
    balance.WAFER: "Wafers",
    balance.chip("commodity"): "Commodity DRAM",
    balance.chip("server"): "Server DRAM",
    balance.chip("hbm"): "HBM",
}

_LABELS = {
    "fab_startup": "Fab Startup",
    "module_assembler": "Module Assembler",
    "broker": "Broker",
    "data_center": "Data Center",
    "office": "Office",
    "warehouse": "Warehouse",
    "grid": "Grid connection",
    "fab": "Fab",
    "test_lab": "Test lab",
    "commodity": "Commodity DRAM",
    "server": "Server DRAM",
    "hbm": "HBM",
    "no_power": "not enough power",
    "no_engineers": "not enough engineers",
    "no_wafers": "out of wafers",
    "storage_full": "warehouse full",
}

_REASONS = {
    "not_enough_capital": "not enough capital",
    "not_enough_goods": "not enough goods in stock",
    "no_storage": "not enough free warehouse space",
    "no_office_space": "not enough office space",
    "too_many_constructions": "two construction projects are already running",
    "too_many_orders": "too many open orders",
    "self_trade": "it would trade against your own order",
    "building_busy": "the building is under construction",
    "max_level": "the building is at its maximum level",
    "level_too_low": "the test lab level is too low for that grade",
}


def credits(cents: int | None) -> str:
    if cents is None:
        return "–"
    sign = "−" if cents < 0 else ""
    whole, frac = divmod(abs(cents), balance.CREDIT)
    return f"{sign}{whole:,}.{frac:02d} cr"


def duration(seconds: int | None) -> str:
    if seconds is None:
        return ""
    if seconds < 60:
        return "under a minute"
    minutes = seconds // 60
    if minutes < 60:
        return f"{minutes} min"
    return f"{minutes // 60} h {minutes % 60:02d} min"


def item_label(item: str) -> str:
    return _ITEM_LABELS.get(item, item)


def label(key: str | None) -> str:
    if key is None:
        return ""
    return _LABELS.get(key, key.replace("_", " ").capitalize())


def reason(code: str) -> str:
    if code.startswith("invalid_"):
        return f"invalid {code.removeprefix('invalid_').replace('_', ' ')}"
    return _REASONS.get(code, code.replace("_", " "))


def describe_action(kind: str, params: dict[str, Any]) -> str:
    match kind:
        case "build":
            grade = f" for {label(params['grade'])}" if params.get("grade") else ""
            return f"Build a {label(params.get('kind'))}{grade}"
        case "upgrade":
            return f"Upgrade building #{params.get('building_id')}"
        case "hire":
            return f"Hire {params.get('count')} engineer(s)"
        case "fire":
            return f"Let {params.get('count')} engineer(s) go"
        case "configure":
            return f"Switch test lab #{params.get('building_id')} to {label(params.get('grade'))}"
        case "place_order":
            return (
                f"{str(params.get('side', '')).capitalize()} {params.get('amount')} "
                f"{item_label(str(params.get('item')))} at {credits(params.get('price'))}"
            )
        case "cancel_order":
            return f"Cancel order #{params.get('order_id')}"
    return label(kind)


def describe_event(event: dict[str, Any], names: dict[int, str]) -> str:
    """One line of feed text. `names` maps company ids to company names."""
    p = event["payload"]
    kind = event["kind"]
    match kind:
        case "action_rejected":
            return f"Refused: {label(p['action'])}, because {reason(p['reason'])}."
        case "build_done":
            return f"Construction of a {label(p['kind'])} has started."
        case "upgrade_done":
            return f"Upgrade of building #{p['building_id']} to level {p['level']} has started."
        case "building_completed":
            return f"{label(p['kind'])} #{p['building_id']} is ready (level {p['level']})."
        case "building_idle":
            return f"{label(p['kind'])} #{p['building_id']} stands still: {label(p['reason'])}."
        case "building_running":
            return f"{label(p['kind'])} #{p['building_id']} is running again."
        case "hire_done":
            return f"Hired {p['count']} engineer(s); you now have {p['engineers']}."
        case "fire_done":
            return f"Let {p['count']} engineer(s) go; you now have {p['engineers']}."
        case "configure_done":
            return f"Test lab #{p['building_id']} now makes {label(p['grade'])}."
        case "payroll":
            return f"Payroll: {credits(p['amount'])}."
        case "overdrawn":
            return f"Your account is overdrawn: {credits(p['capital'])}."
        case "place_order_done":
            return (
                f"Order #{p['order_id']} placed: {p['side']} {p['amount']} "
                f"{item_label(p['item'])} at {credits(p['price'])}."
            )
        case "cancel_order_done":
            return f"Order #{p['order_id']} cancelled."
        case "order_expired":
            return f"Order #{p['order_id']} expired; {p['amount']} unit(s) returned."
        case "order_filled":
            other = names.get(p["counterparty"], "the world market")
            verb = "Bought" if p["side"] == "buy" else "Sold"
            word = "from" if p["side"] == "buy" else "to"
            fee = f" (fee {credits(p['fee'])})" if p.get("fee") else ""
            return (
                f"{verb} {p['amount']} {item_label(p['item'])} {word} {other} "
                f"at {credits(p['price'])}{fee}."
            )
        case "trade":
            return f"Trade: {p['amount']} {item_label(p['item'])} at {credits(p['price'])}."
    return label(kind)
