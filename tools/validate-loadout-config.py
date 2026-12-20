#!/usr/bin/env python3
"""Validate loadout TSV metadata, value types and references without database access."""

from __future__ import annotations

import argparse
import csv
import json
import re
from pathlib import Path

from config_source import ConfigError, config_records, read_config

TABLES = (
    "BattleEquipCfg", "PlayerInitRoleCfg", "EquipmentSlotCfg", "LoadoutInitCfg",
    "SoulJadeCfg", "SoulJadeLevelCfg", "SoulJadeEffectAffixCfg", "BattlePassiveCfg",
    "TalentBranchCfg", "TalentNodeCfg", "TalentRuleCfg", "ItemCfg", "BuffCfg",
)
# ItemCfg.type 取值，与服务端 asset 包常量一致。
ITEM_NORMAL, ITEM_EQUIPMENT, ITEM_SOUL_JADE = 1, 2, 3
# BuffCfg.value_type 取值，与 glconf 常量一致。
BUFF_FLAT, BUFF_PERMILLE = 1, 2
# 魂玉只允许八种数值词条。合道只放大所在魂玉的其他数值词条。
JADE_ATTRIBUTES = {202, 302, 402, 502, 602, 702, 802, 902}
JADE_HEDAO = 902
INTEGER = re.compile(r"^[+-]?[0-9]+$")


def require(condition: bool, message: str) -> None:
    if not condition:
        raise ConfigError(message)


def integer(value: object, bits: int, where: str) -> None:
    require(type(value) is int, f"{where}: expected int{bits}, got {value!r}")
    require(-(2 ** (bits - 1)) <= value < 2 ** (bits - 1), f"{where}: int{bits} overflow")


def object_pairs(pairs: list[tuple[str, object]]) -> dict:
    result = {}
    for key, value in pairs:
        require(key not in result, f"duplicate JSON field {key!r}")
        result[key] = value
    return result


def value_type(raw: str, declared: str, where: str) -> None:
    if declared in ("int", "long"):
        require(bool(INTEGER.fullmatch(raw)), f"{where}: invalid integer syntax {raw!r}")
        integer(int(raw), 32 if declared == "int" else 64, where)
    elif declared == "bool":
        require(raw.lower() in ("0", "1", "true", "false"), f"{where}: invalid boolean")
    elif declared == "string":
        return
    elif declared in ("int[]", "TypIDVal[]"):
        try:
            values = json.loads(raw, object_pairs_hook=object_pairs)
        except (json.JSONDecodeError, ConfigError) as error:
            raise ConfigError(f"{where}: {error}") from error
        require(isinstance(values, list), f"{where}: expected JSON array")
        for index, value in enumerate(values):
            child = f"{where}[{index}]"
            if declared == "int[]":
                integer(value, 32, child)
                continue
            require(isinstance(value, dict), f"{child}: expected TypIDVal object")
            require(set(value) == {"typ", "id", "val", "pro"}, f"{child}: invalid TypIDVal fields")
            require(value["typ"] == "buff", f"{child}.typ: modifier must reference BuffCfg")
            integer(value["id"], 32, child + ".id")
            integer(value["val"], 64, child + ".val")
            integer(value["pro"], 32, child + ".pro")
    else:
        raise ConfigError(f"{where}: unsupported declared type {declared!r}")


def load_table(root: Path, name: str) -> dict[int, dict]:
    path = root / (name + ".tsv")
    physical = []
    with path.open(encoding="utf-8-sig", newline="") as source:
        reader = csv.reader(source, delimiter="\t", strict=True)
        for row in reader:
            physical.append((reader.line_num, row))
    require(len(physical) >= 9, f"{path}: missing metadata")
    headers = [row for _, row in physical[:7]]
    width = len(headers[0])
    # 无自定义类型时参数行允许整行留空，与配置加载器的空列补齐规则一致。
    if not any(headers[5]):
        headers[5] = [""] * width
    for index, row in enumerate(headers):
        require(len(row) == width, f"{path}:{index+1}: metadata column count differs")
    for index in (3, 4):
        require(len(set(headers[index])) == width and all(headers[index]),
                f"{path}:{index+1}: empty or duplicate field name")
    for column, declared in enumerate(headers[2]):
        if not headers[1][column] and headers[4][column] == "param_notes":
            continue
        require(headers[1][column] in ("s", "cs", "sc", "c"), f"{path}: unexpected field domain")
        prefix = "ARR" if declared.endswith("[]") else {"int": "INT", "long": "LONG", "string": "STR", "bool": "BOL"}.get(declared)
        require(prefix is not None and headers[0][column].split("_", 2)[1] == prefix,
                f"{path}: type tag mismatch at column {column+1}")
        if declared == "TypIDVal[]":
            require(headers[5][column] == "TypIDVal_P_cspb", f"{path}: wrong modifier structure binding")
    for line, row in physical[9:]:
        if not any(row):
            continue
        require(len(row) == width, f"{path}:{line}: expected {width} columns, got {len(row)}")
        for index, raw in enumerate(row):
            value_type(raw, headers[2][index], f"{path}:{line}:{headers[4][index]}")
    fields = read_config(path)
    if name == "BattlePassiveCfg":
        # 只在本次校验中读取客户端列，确保展示的成长基值与服务器实际参数一致。
        fields["domain"] = ["cs" if domain == "c" else domain for domain in fields["domain"]]
    parsed = config_records(fields)
    result = {}
    for record in parsed:
        record_id = record["id"]
        require(record_id not in result, f"{path}: duplicate id {record_id}")
        result[record_id] = record
    if name == "SoulJadeEffectAffixCfg":
        require(not result, f"{path}: discontinued effect affix table must be empty")
    else:
        require(bool(result), f"{path}: empty table")
    return result


def validate_passive_growth(passive, durations, max_level):
    where = f"BattlePassiveCfg id={passive['id']}"
    field, base, step = (passive[k] for k in ("growth_field", "growth_base", "growth_step"))
    unit = passive["growth_unit"]
    require(field and passive["growth_label"].strip() and unit in ("%", "秒", "点"),
            where + ": missing or invalid growth metadata")
    require(step < 0 if field == "cooldown" else step > 0, where + ": invalid growth step")
    final = base + (max_level - 1) * step
    integer(final, 32, where + ": final growth value")
    require(final >= 0, where + ": negative final growth value")
    description = passive["description"]
    require(description.count("{value}") == (0 if field == "cooldown" else 1)
            and not re.search(r"[{}]", description.replace("{value}", "")),
            where + ": invalid growth placeholder")
    columns = {"damage": "damage_coefficient_permille", "bonus": "bonus_damage_permille",
               "heal": "heal_coefficient_permille", "cooldown": "trigger_cooldown_ms"}
    if field in columns:
        expected = passive[columns[field]]
        require(unit == ("秒" if field == "cooldown" else "%"), where + ": invalid growth unit")
    elif field == "duration":
        expected = durations.get(passive["status_id"])
        require(unit == "秒", where + ": invalid duration unit")
    elif field == "extra":
        require(base == 0 and unit == "%" and step == 50 and final <= 1000,
                where + ": invalid extra chance growth")
        return
    else:
        match = re.fullmatch(r"param(0|[1-9][0-9]*)", field)
        require(match and int(match[1]) < len(passive["params"]), where + ": invalid growth parameter")
        expected = passive["params"][int(match[1])]
    require(base == expected and base > 0, where + ": growth base differs from battle value")


def validate(root: Path) -> dict[str, int]:
    tables = {name: load_table(root, name) for name in TABLES}
    slots, equipment = tables["EquipmentSlotCfg"], tables["BattleEquipCfg"]
    role_ids = {row["id"] for row in config_records(read_config(root / "BattleRoleCfg.tsv"))}
    items, buffs = tables["ItemCfg"], tables["BuffCfg"]
    for buff_id, row in buffs.items():
        require(1 <= row["attr"] <= 9, f"BuffCfg id={buff_id}: unsupported battle attribute")
        require(row["value_type"] in (BUFF_FLAT, BUFF_PERMILLE), f"BuffCfg id={buff_id}: invalid value type")
        require(buff_id == row["attr"] * 100 + row["value_type"], f"BuffCfg id={buff_id}: mismatched attribute or value type")
        require(row["attr"] <= 4 or row["value_type"] == BUFF_PERMILLE, f"BuffCfg id={buff_id}: expected permille value")
        require(bool(row["name"]), f"BuffCfg id={buff_id}: missing name")

    def check_buffs(modifiers, where):
        for modifier in modifiers:
            require(modifier["id"] in buffs, f"{where}: buff {modifier['id']} missing in BuffCfg")
            require(modifier["val"] >= 0, f"{where}: negative buff value")
    permille_buffs = {buff_id for buff_id, row in buffs.items() if row["value_type"] == BUFF_PERMILLE}
    for item_id, row in items.items():
        require(item_id > 0 and row["type"] in (ITEM_NORMAL, ITEM_EQUIPMENT, ITEM_SOUL_JADE), f"ItemCfg id={item_id}: invalid type")
        require(bool(row["name"]) and bool(row["icon_key"]), f"ItemCfg id={item_id}: missing display metadata")
        require(row["initial_count"] >= 0, f"ItemCfg id={item_id}: negative initial count")
        require(row["type"] == ITEM_NORMAL or row["initial_count"] == 0, f"ItemCfg id={item_id}: only normal resources have initial count")
    for item_id, row in equipment.items():
        require(row["slot"] in slots, f"BattleEquipCfg id={item_id}: missing slot")
        require(row["initial_level"] > 0 and row["initial_refine_level"] >= 0,
                f"BattleEquipCfg id={item_id}: invalid initial progression")
        require(bool(row["rarity"]), f"BattleEquipCfg id={item_id}: missing rarity")
        check_buffs(row["modifier"], f"BattleEquipCfg id={item_id}")
        require(items.get(item_id, {}).get("type") == ITEM_EQUIPMENT, f"BattleEquipCfg id={item_id}: missing equipment entry in ItemCfg")
    for row in tables["PlayerInitRoleCfg"].values():
        require(row["role_config_id"] in role_ids, "PlayerInitRoleCfg: missing battle role")
    levels, jades = tables["SoulJadeLevelCfg"], tables["SoulJadeCfg"]
    previous = None
    for level, row in sorted(levels.items()):
        where = f"SoulJadeLevelCfg id={level}"
        attributes = row["allowed_attributes"]
        require(level > 0, where + ": invalid level")
        require(len(attributes) == len(set(attributes)) and set(attributes) <= permille_buffs, where + ": attribute pool must use permille BuffCfg ids")
        require(set(attributes) <= JADE_ATTRIBUTES, where + ": unsupported soul jade attribute")
        require(1 <= row["affix_count"] <= len(attributes), where + ": affix count exceeds pool")
        require(row["upgrade_cost"] >= 0, where + ": invalid material cost")
        require(level == max(levels) or row["upgrade_cost"] > 0, where + ": non-final upgrade is free")
        maximum = row["refine_max_permille"]
        require(0 < row["refine_min_permille"] <= maximum, where + ": invalid refine range")
        require(row["upgrade_permille"] == 0, where + ": upgrading cannot change numerical affixes")
        if JADE_HEDAO in attributes:
            integer(maximum * 10, 32, where + ": scaled hedao value")
        if previous is not None:
            require(row["affix_count"] >= previous["affix_count"], where + ": upgrading removes affixes")
            require(set(previous["allowed_attributes"]) <= set(attributes), where + ": upgrading invalidates existing affixes")
        previous = row
    passives = tables["BattlePassiveCfg"]
    first = levels[min(levels)]
    innate = set()
    for item_id, row in jades.items():
        scale = 10 if row["initial_attribute"] == JADE_HEDAO else 1
        require(row["initial_attribute"] in first["allowed_attributes"] and
                0 < row["initial_permille"] <= first["refine_max_permille"] * scale,
                f"SoulJadeCfg id={item_id}: invalid initial affix")
        require(bool(row["rarity"]), f"SoulJadeCfg id={item_id}: missing rarity")
        require(items.get(item_id, {}).get("type") == ITEM_SOUL_JADE, f"SoulJadeCfg id={item_id}: missing soul jade entry in ItemCfg")
        core = row["innate_effect_id"]
        require(core in passives and core not in innate and passives[core]["trigger_mode"] in (1, 2, 3, 4, 5),
                f"SoulJadeCfg id={item_id}: invalid innate effect")
        innate.add(core)
        require(row["branch_a"] == row["branch_b"] == 0, f"SoulJadeCfg id={item_id}: invalid branch")
    require(innate == set(passives), "unbound soul jade passive")
    durations = {r["id"]: r["duration_ms"] for r in config_records(read_config(root / "BattleStatusCfg.tsv"))}
    for key in innate:
        sources = set(passives[key]["source_passive_ids"])
        require(key not in sources and sources <= innate, f"BattlePassiveCfg id={key}: invalid soul jade dependency")
        validate_passive_growth(passives[key], durations, max(levels))
    for row in tables["LoadoutInitCfg"].values():
        require(row["soul_jade_slot_count"] > 0, "LoadoutInitCfg: invalid slot count")
        require(items.get(row["essence_item_id"], {}).get("type") == ITEM_NORMAL, "LoadoutInitCfg: essence_item_id must be a normal resource in ItemCfg")
    nodes, branches = tables["TalentNodeCfg"], tables["TalentBranchCfg"]
    positions, roots = set(), {}
    for node_id, row in nodes.items():
        where = f"TalentNodeCfg id={node_id}"
        branch, parent = row["branch_id"], row["parent_id"]
        require(branch in branches, where + ": missing branch")
        position = (branch, row["ui_index"])
        require(row["ui_index"] >= 0 and position not in positions, where + ": invalid or duplicate UI position")
        positions.add(position)
        require(all(row[key] for key in ("name", "effect", "icon_key")), where + ": missing display metadata")
        check_buffs(row["buffs"], where)
        if row["is_root"]:
            require(parent == -1 and row["point_cost"] == 0, where + ": root must be free and parentless")
            roots[branch] = roots.get(branch, 0) + 1
        else:
            require(row["point_cost"] > 0 and parent in nodes, where + ": missing prerequisite or invalid cost")
            require(nodes[parent]["branch_id"] == branch, where + ": prerequisite crosses branch")
        visited, current = set(), node_id
        while current != -1:
            require(current in nodes and current not in visited, where + ": missing or cyclic prerequisite")
            visited.add(current)
            current = nodes[current]["parent_id"]
    require(all(roots.get(branch) == 1 for branch in branches), "TalentBranchCfg: each branch needs one free root")
    total_cost = sum(row["point_cost"] for row in nodes.values())
    for row in tables["TalentRuleCfg"].values():
        require(all(row[key] >= 0 for key in ("base_points", "level_point_start", "points_per_level", "points_per_breakthrough")), "TalentRuleCfg: negative point rule")
        require(row["base_points"] <= row["max_points"] <= total_cost, "TalentRuleCfg: point cap does not fit configured nodes")
    return {name: len(records) for name, records in tables.items()}


def self_test() -> None:
    value_type("2147483647", "int", "test")
    value_type("[1,2,3]", "int[]", "test")
    for value, declared in (("2147483648", "int"), ("1.0", "int"), ("[true]", "int[]"), ("{}", "int[]"), ("nan", "long")):
        try:
            value_type(value, declared, "negative fixture")
        except ConfigError:
            continue
        raise AssertionError(f"invalid value accepted: {value!r}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config_path", type=Path)
    args = parser.parse_args()
    self_test()
    try:
        counts = validate(args.config_path.resolve())
    except (ConfigError, OSError, csv.Error) as error:
        raise SystemExit(str(error))
    print("Loadout TSV validation passed (working tree; no database access):")
    for name, count in counts.items():
        print(f"  {name}: {count} records")
