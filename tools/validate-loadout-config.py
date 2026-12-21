#!/usr/bin/env python3
"""Validate loadout TSV metadata, value types and references without database access."""

from __future__ import annotations

import argparse
import csv
import json
import re
from collections import Counter
from pathlib import Path

from config_source import ConfigError, config_records, read_config

TABLES = (
    "BattleEquipCfg", "PlayerInitRoleCfg", "EquipmentSlotCfg", "LoadoutInitCfg",
    "SoulJadeCfg", "SoulJadeLevelCfg", "BattleRoleCfg", "BattleSkillCfg", "BattleSkillTriggerCfg",
    "BattleSkillConditionCfg", "BattleSkillEffectCfg",
    "TalentBranchCfg", "TalentNodeCfg", "TalentRuleCfg", "ItemCfg", "BuffCfg",
)
# BattleSkillCfg.skill_type 与战斗技能的释放规则一一对应。
SKILL_BASIC, SKILL_ACTIVE, SKILL_PASSIVE = 1, 2, 3
CAST_RULES = {SKILL_BASIC: "basic", SKILL_ACTIVE: "active", SKILL_PASSIVE: "passive"}
EVENT_BASIC_COMMAND, EVENT_ACTIVE_COMMAND = 1, 2
EVENT_ATTACK_FINISHED = 14
COOLDOWN_CAST = 1
EFFECT_DAMAGE, EFFECT_HEAL, EFFECT_STATUS = 1, 2, 3
EFFECT_OPEN_WINDOW = 84
# 已改为通用效果的按技能命名效果，编号停用不复用。
RETIRED_EFFECTS = {43, 44, 50, 57, 60, 62, 64, 72, 76, 78, 80, 81}
# 通用效果的参数名，作用对象由 target_rule 指定，0 为当前目标。
GENERIC_EFFECTS = {
    85: ["value", "duration_ms"], 86: ["value", "duration_ms"], 87: ["value", "duration_ms"],
    88: ["coefficient", "crit"], 89: ["value", "duration_ms"], 90: ["value", "duration_ms"],
    91: ["value", "duration_ms"], 92: ["duration_ms"],
}
COMMAND_EVENTS = {SKILL_BASIC: EVENT_BASIC_COMMAND, SKILL_ACTIVE: EVENT_ACTIVE_COMMAND}
COMMAND_EFFECTS = {EFFECT_DAMAGE, EFFECT_HEAL, EFFECT_STATUS}

# 条件枚举 6 和 8～52 已废弃。每种条件限定允许时机和 (compare, value, ref_id) 的取值范围。
CONDITION_ALWAYS, CONDITION_CHARGE, CONDITION_COMBO_WINDOW = 1, 3, 7
CONDITION_PROTECTION, CONDITION_CAST_PAIR = 69, 73
SCOPE_TRIGGER, SCOPE_COUNTER = 0, 1
ALL_EVENTS = set(range(1, 53))
GENERIC_EVENTS = {*range(7, 14), 15, 16}
UNIT_EVENTS = ALL_EVENTS - GENERIC_EVENTS
PHASE_EVENTS = UNIT_EVENTS - set(COMMAND_EVENTS.values()) - {EVENT_ATTACK_FINISHED}
TARGET_STATUS_EVENTS = UNIT_EVENTS | {15}
ZERO, POSITIVE = (0,), range(1, 2**31)
COMPARE, PERMILLE = range(1, 7), range(1, 1001)
NO_ARGS = (ZERO, ZERO, ZERO)
NUMBER = (COMPARE, range(2**31), ZERO)
RATIO = (COMPARE, PERMILLE, ZERO)
THRESHOLD = (ZERO, POSITIVE, ZERO)
PERCENT = (ZERO, PERMILLE, ZERO)
CONDITION_RULES = {
    CONDITION_ALWAYS: (ALL_EVENTS - {EVENT_ATTACK_FINISHED}, NO_ARGS),
    2: (PHASE_EVENTS, NO_ARGS),  # 冷却就绪
    CONDITION_CHARGE: ((EVENT_ATTACK_FINISHED,), (ZERO, POSITIVE, POSITIVE)),
    4: (GENERIC_EVENTS, THRESHOLD),  # 每 N 次
    5: (GENERIC_EVENTS, PERCENT),  # 概率
    CONDITION_COMBO_WINDOW: ((13, 15, 16), THRESHOLD),
    53: (UNIT_EVENTS, (ZERO, ZERO, (1, 2, 3))),  # 单位存活
    54: (UNIT_EVENTS, RATIO),  # 当前生命千分比
    55: (UNIT_EVENTS, NO_ARGS),  # 单人战斗
    56: (UNIT_EVENTS, (ZERO, ZERO, (2, 3))),  # 单位是持有者
    57: (TARGET_STATUS_EVENTS, (ZERO, ZERO, (1, 2))),  # 目标有指定状态
    58: (UNIT_EVENTS, NO_ARGS),  # 目标防御降低
    59: (UNIT_EVENTS, NO_ARGS),  # 发起者与持有者同阵营
    60: (UNIT_EVENTS, NO_ARGS),  # 目标受伤
    61: ((3,), NO_ARGS),  # 反击
    62: (PHASE_EVENTS, NUMBER),  # 本技能计数
    63: ((19,), NO_ARGS),  # 目标配合窗口内
    64: ((29,), PERCENT),  # 生命跌破阈值
    65: ((30, 31), NO_ARGS),  # 事件发生时单人
    66: ((23, 3), NO_ARGS),  # 已使用强制暴击
    67: ((27,), NO_ARGS),  # 已格挡
    68: ((29, 43), RATIO),  # 受击后生命千分比
    CONDITION_PROTECTION: ((29,), THRESHOLD),  # 共享保护期已结束
    70: ((28,), RATIO),  # 本次伤害占最大生命千分比
    71: ((42, 44), NUMBER),  # 暂缓剩余次数
    72: ((37,), NO_ARGS),  # 新增控制
    CONDITION_CAST_PAIR: ((6,), THRESHOLD),  # 窗口内不同技能配对
    74: ((5,), NO_ARGS),  # 其他主动技能冷却中
    75: ((47, 38, 39), NO_ARGS),  # 存在印记
    76: ((39,), (ZERO, ZERO, (49,))),  # 已绑定指定联动
    77: (PHASE_EVENTS, NUMBER),  # 本次结算值
    78: ((39,), NUMBER),  # 状态剩余时间
    79: ((39,), NUMBER),  # 状态层数
    80: ((20, 36), NO_ARGS),  # 来源为周期伤害
    81: ((20,), NO_ARGS),  # 持有来源技能
    82: ((34,), NUMBER),  # 已抵消次数
    83: ((43, 44), NO_ARGS),  # 驱散成功
    84: ((44,), NO_ARGS),  # 目标免控
    85: ((36, 44, 45), NO_ARGS),  # 来源状态满层
    86: ((43,), NO_ARGS),  # 施法含治疗
    87: ((49,), NO_ARGS),  # 死亡阶段
    88: ((49,), NO_ARGS),  # 有存活敌人
    89: ((48,), NUMBER),  # 印记自身命中次数
    90: ((48,), NUMBER),  # 印记不同命中者数
    91: ((50,), NO_ARGS),  # 存在受伤友方
    92: ((51,), (ZERO, ZERO, (4, 5))),  # 核心积攒未满
    93: ((51,), (ZERO, ZERO, (4, 5))),  # 携带指定核心
    94: ((52,), NO_ARGS),  # 时间窗口内
    95: ((41,), NUMBER),  # 当前目标计数
    96: ((40,), NO_ARGS),  # 护盾被击破
    97: (TARGET_STATUS_EVENTS, NO_ARGS),  # 目标减速
    98: ((3,), NO_ARGS),  # 暴击
}
SKILL_ENUMS = {
    "event_type": ALL_EVENTS, "condition_type": CONDITION_RULES.keys(), "effect_type": (set(range(1, EFFECT_OPEN_WINDOW + 1)) - RETIRED_EFFECTS) | GENERIC_EFFECTS.keys(),
    "cooldown_policy": range(1, 6), "counter_type": range(5), "scope": (SCOPE_TRIGGER, SCOPE_COUNTER),
}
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
    parsed = config_records(read_config(path))
    result = {}
    for record in parsed:
        record_id = record["id"]
        require(record_id not in result, f"{path}: duplicate id {record_id}")
        result[record_id] = record
    require(bool(result), f"{path}: empty table")
    return result


def validate_skill_enum(row: dict, field: str, where: str) -> None:
    value = row.get(field)
    require(type(value) is int and value in SKILL_ENUMS[field], f"{where}: invalid {field} {value!r}")


def validate_skill_conditions(triggers, conditions):
    """按触发规则逐条校验其引用的条件。同一条件行可被多个规则引用，分别按各规则的时机判定。"""
    for key, trigger in triggers.items():
        where_trigger = f"BattleSkillTriggerCfg id={key}"
        rows = [conditions[cid] for cid in trigger["condition_ids"]]
        groups = [row["group_id"] for row in rows]
        # 引用顺序决定分组顺序，同组的条件必须连续且组号不递减。
        require(groups == sorted(groups), where_trigger + ": condition groups must be ordered")
        counts = Counter(row["scope"] for row in rows)
        seen, shared_values = set(), None
        charge_groups = Counter()
        for row in rows:
            where = f"BattleSkillConditionCfg id={row['id']} (trigger {key})"
            validate_skill_enum(row, "condition_type", where)
            validate_skill_enum(row, "scope", where)
            require(row["id"] > 0 and row["group_id"] > 0, where + ": invalid condition")
            scope = row["scope"]
            require(scope == SCOPE_TRIGGER or trigger["counter_type"] != 0, where + ": counter condition without counter")
            kind, event = row["condition_type"], trigger["event_type"]
            events, (comparisons, values, refs) = CONDITION_RULES[kind]
            require(event in events, where + ": invalid condition for event")
            require(type(row.get("compare")) is int and row["compare"] in comparisons, where + ": invalid compare")
            require(type(row.get("negate")) is int and row["negate"] in (0, 1), where + ": invalid negate")
            require(row["value"] in values and row["ref_id"] in refs, where + ": invalid condition value or reference")
            if kind in (CONDITION_PROTECTION, CONDITION_CAST_PAIR):
                require(scope == SCOPE_TRIGGER, where + ": condition only allowed in trigger scope")
            if event == EVENT_ATTACK_FINISHED:
                # 只包含附加条件的组也要登记，避免漏掉没有积攒条件的分支。
                charge_groups[row["group_id"]] += int(kind == CONDITION_CHARGE)
            if kind in (CONDITION_CAST_PAIR, CONDITION_CHARGE):
                # 各组共用施法记录或积攒进度，阈值和每次命中增量必须相同。
                params = (row["value"], row["ref_id"])
                name = "cast window" if kind == CONDITION_CAST_PAIR else "charge parameters"
                shared_values = shared_values or params
                require(shared_values == params, where + f": inconsistent {name}")
            if kind == CONDITION_COMBO_WINDOW:
                require(len(trigger["source_skill_ids"]) > 1, where + ": insufficient combo sources")
            if kind == CONDITION_ALWAYS:
                require(counts[scope] == 1, where + ": redundant always condition")
            if kind in (CONDITION_ALWAYS, CONDITION_CHARGE):
                require(not row["negate"], where + ": invalid negate")
            group_key = (scope, row["group_id"], kind, row["ref_id"], row["compare"])
            require(group_key not in seen, where + ": duplicate condition in group")
            seen.add(group_key)
        if trigger["event_type"] == EVENT_ATTACK_FINISHED:
            require(charge_groups and all(count == 1 for count in charge_groups.values()),
                    where_trigger + ": require one charge condition per group")


def validate_skills(tables, statuses):
    """校验技能档位、触发、条件和效果的引用关系。上级用列表引用下级，同一下级行可被多个上级共用。"""
    skills, triggers = tables["BattleSkillCfg"], tables["BattleSkillTriggerCfg"]
    conditions, effects = tables["BattleSkillConditionCfg"], tables["BattleSkillEffectCfg"]
    skill_ids = {row["skill_id"] for row in skills.values()}
    # 先校验枚举，避免引用方的组合校验掩盖真正的枚举错误。
    for key, row in triggers.items():
        where = f"BattleSkillTriggerCfg id={key}"
        for field in ("event_type", "cooldown_policy", "counter_type"):
            validate_skill_enum(row, field, where)
    for key, row in effects.items():
        validate_skill_enum(row, "effect_type", f"BattleSkillEffectCfg id={key}")
    bases = {}
    for key, row in sorted(skills.items()):
        where = f"BattleSkillCfg id={key}"
        require(key > 0 and row["skill_id"] > 0, where + ": invalid skill id")
        require(row["name"].strip() and CAST_RULES.get(row["skill_type"]) == row["cast_rule"],
                where + ": invalid skill type or cast rule")
        require(min(row["cooldown_ms"], row["initial_cooldown_ms"], row["monster_windup_ms"]) >= 0, where + ": negative cooldown")
        require(row["charge_kind"] == 0 or (row["skill_type"] == SKILL_PASSIVE and row["charge_kind"] in (4, 5)),
                where + ": invalid charge kind")
        require(row["skill_id"] not in row["display_source_ids"] and set(row["display_source_ids"]) <= skill_ids,
                where + ": invalid display source")
        refs = row["trigger_ids"]
        require(refs and len(set(refs)) == len(refs) and set(refs) <= triggers.keys(), where + ": invalid trigger_ids")
        # 同一技能各档位只允许数值不同，类型、名称、释放规则和积攒类型保持一致。
        base = bases.setdefault(row["skill_id"], row)
        require(all(base[f] == row[f] for f in ("name", "skill_type", "cast_rule", "charge_kind", "target_rule")),
                where + f": differs from other levels of skill {row['skill_id']}")
        description = row["description"]
        require(description.count("{value}") <= 1 and not re.search(r"[{}]", description.replace("{value}", "")),
                where + ": invalid description placeholder")
        command = COMMAND_EVENTS.get(row["skill_type"])
        for tid in refs:
            trigger = triggers[tid]
            twhere = f"BattleSkillTriggerCfg id={tid} (skill {key})"
            if command:
                require(len(refs) == 1 and trigger["event_type"] == command and trigger["cooldown_policy"] == COOLDOWN_CAST
                        and trigger["relation"] == 1 and not trigger["source_skill_ids"], twhere + ": invalid command trigger")
            else:
                require(trigger["event_type"] not in COMMAND_EVENTS.values() and trigger["cooldown_policy"] != COOLDOWN_CAST,
                        twhere + ": passive cannot register command trigger")
            # 监听本技能时须由同一档位的另一条规则共用效果列表，主触发规则不能依赖自身。
            shares = any(other != tid and triggers[other]["effect_ids"] == trigger["effect_ids"] for other in refs)
            sources = trigger["source_skill_ids"]
            require((shares or row["skill_id"] not in sources) and len(set(sources)) == len(sources) and set(sources) <= skill_ids,
                    twhere + ": invalid source skill")
            if command:
                target = row["target_rule"]
                for eid in trigger["effect_ids"]:
                    effect = effects[eid]
                    require(effect["effect_type"] in COMMAND_EFFECTS and target in (1, 2, 3, 4) and effect["target_rule"] in (0, target)
                            and (effect["effect_type"] == EFFECT_STATUS) == bool(effect["status_id"])
                            and not effect["params"] and effect["value_basis"] == 0, f"BattleSkillEffectCfg id={eid}: invalid command effect")
    for key, row in triggers.items():
        where = f"BattleSkillTriggerCfg id={key}"
        require(not row["counter_type"] or row["event_type"] in PHASE_EVENTS, where + ": invalid counter_type for event")
        for name, ids, table in (("condition_ids", row["condition_ids"], conditions), ("effect_ids", row["effect_ids"], effects)):
            require(len(set(ids)) == len(ids) and set(ids) <= table.keys(), where + f": invalid {name}")
        require(row["effect_ids"], where + ": trigger without effects")
        for eid in row["effect_ids"]:
            effect = effects[eid]
            if effect["effect_type"] == EFFECT_OPEN_WINDOW:
                keys = effect["param_keys"].split(",") if effect["param_keys"] else []
                require(row["event_type"] in (18, 51) and keys == ["window_ms", "scope"]
                        and effect["params"][0] > 0 and effect["params"][1] in (1, 2),
                        f"BattleSkillEffectCfg id={eid}: invalid window parameters")
    validate_skill_conditions(triggers, conditions)
    for key, row in effects.items():
        where = f"BattleSkillEffectCfg id={key}"
        require(min(row["duration_ms"], row["flat"], row["coefficient"]) >= 0 and 0 <= row["extra_chance_permille"] <= 1000,
                where + ": invalid effect value")
        require(row["status_id"] in statuses or (row["status_id"] == 0 and row["effect_type"] != EFFECT_STATUS
                                                and not row["duration_ms"] and not row["shared_status"] and not row["status_target_rule"]),
                where + ": missing status")
        keys = row["param_keys"].split(",") if row["param_keys"] else []
        require(len(keys) == len(set(keys)) == len(row["params"]) and all(k and k == k.strip() for k in keys),
                where + ": invalid effect parameter keys")
        if row["effect_type"] in GENERIC_EFFECTS:
            require(keys == GENERIC_EFFECTS[row["effect_type"]] and 0 <= row["target_rule"] <= 4
                    and not (row["status_id"] or row["coefficient"] or row["flat"] or row["value_basis"] or row["extra_chance_permille"]),
                    where + ": invalid generic effect")
    used_triggers = {tid for row in skills.values() for tid in row["trigger_ids"]}
    require(used_triggers == triggers.keys(), "BattleSkillTriggerCfg: unreferenced trigger")
    require({cid for row in triggers.values() for cid in row["condition_ids"]} == conditions.keys(),
            "BattleSkillConditionCfg: unreferenced condition")
    require({eid for row in triggers.values() for eid in row["effect_ids"]} == effects.keys(),
            "BattleSkillEffectCfg: unreferenced effect")


def validate_fighter_skills(rows, name, skills):
    for row in rows:
        where = f"{name} id={row['id']}"
        require(skills.get(row["basic_skill_id"], {}).get("skill_type") == SKILL_BASIC, where + ": invalid basic skill")
        for skill_id in row["active_skill_ids"]:
            require(skills.get(skill_id, {}).get("skill_type") == SKILL_ACTIVE, where + ": invalid active skill")


def validate(root: Path) -> dict[str, int]:
    tables = {name: load_table(root, name) for name in TABLES}
    slots, equipment = tables["EquipmentSlotCfg"], tables["BattleEquipCfg"]
    roles, skills = tables["BattleRoleCfg"], tables["BattleSkillCfg"]
    validate_fighter_skills(roles.values(), "BattleRoleCfg", skills)
    validate_fighter_skills(config_records(read_config(root / "BattleMonsterCfg.tsv")), "BattleMonsterCfg", skills)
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
        skill_id = row["active_skill_id"]
        require(skill_id == 0 or skills.get(skill_id, {}).get("skill_type") == SKILL_ACTIVE,
                f"BattleEquipCfg id={item_id}: invalid active skill")
        require(row["slot"] in slots, f"BattleEquipCfg id={item_id}: missing slot")
        require(row["initial_level"] > 0 and row["initial_refine_level"] >= 0,
                f"BattleEquipCfg id={item_id}: invalid initial progression")
        require(bool(row["rarity"]), f"BattleEquipCfg id={item_id}: missing rarity")
        check_buffs(row["modifier"], f"BattleEquipCfg id={item_id}")
        require(items.get(item_id, {}).get("type") == ITEM_EQUIPMENT, f"BattleEquipCfg id={item_id}: missing equipment entry in ItemCfg")
    for row in tables["PlayerInitRoleCfg"].values():
        require(row["role_config_id"] in roles, "PlayerInitRoleCfg: missing battle role")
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
    passives = {r["skill_id"] for r in skills.values() if r["skill_type"] == SKILL_PASSIVE}
    first = levels[min(levels)]
    innate = set()
    for item_id, row in jades.items():
        scale = 10 if row["initial_attribute"] == JADE_HEDAO else 1
        require(row["initial_attribute"] in first["allowed_attributes"] and
                0 < row["initial_permille"] <= first["refine_max_permille"] * scale,
                f"SoulJadeCfg id={item_id}: invalid initial affix")
        require(bool(row["rarity"]), f"SoulJadeCfg id={item_id}: missing rarity")
        require(items.get(item_id, {}).get("type") == ITEM_SOUL_JADE, f"SoulJadeCfg id={item_id}: missing soul jade entry in ItemCfg")
        # innate_effect_id 为技能编号，level_skill_ids 按魂玉等级列出档位，档位须同属该技能。
        core, bands = row["innate_effect_id"], row["level_skill_ids"]
        require(core in passives and core not in innate and len(bands) == max(levels)
                and all(skills.get(band, {}).get("skill_id") == core for band in bands) and bands[0] == core,
                f"SoulJadeCfg id={item_id}: invalid innate effect or level_skill_ids")
        innate.add(core)
        require(row["branch_a"] == row["branch_b"] == 0, f"SoulJadeCfg id={item_id}: invalid branch")
    # 魂玉只引用技能，不限制其他来源独立配置事件技能。
    statuses = {r["id"] for r in config_records(read_config(root / "BattleStatusCfg.tsv"))}
    validate_skills(tables, statuses)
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
