"""Regression checks for loadout TSV validation; never imports configuration into MongoDB."""

import csv
import importlib.util
import io
import json
import unittest
from pathlib import Path
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location("loadout_validator", Path(__file__).with_name("validate-loadout-config.py"))
VALIDATOR = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(VALIDATOR)
SOURCE = Path(__file__).resolve().parents[2] / "glconf"
EVENT_BASIC_HIT, EVENT_ON_DAMAGED = 3, 7
COOLDOWN_MATCH = 2
EFFECT_BREAK_LINE = 16


class LoadoutConfigTests(unittest.TestCase):
    def setUp(self):
        self.sources = {name + ".tsv": (SOURCE / (name + ".tsv")).read_text(encoding="utf-8-sig")
                        for name in (*VALIDATOR.TABLES, "BattleMonsterCfg", "BattleStatusCfg")}

    def validate(self):
        def open_fixture(path, *args, **kwargs):
            return io.StringIO(self.sources[path.name], newline="")
        with patch.object(Path, "open", open_fixture):
            return VALIDATOR.validate(SOURCE)

    def change(self, table, record_id, column, value):
        name = table + ".tsv"
        rows = list(csv.reader(io.StringIO(self.sources[name]), delimiter="\t"))
        index = rows[4].index(column)
        for row in rows[9:]:
            if row and row[0] == str(record_id):
                row[index] = value
                break
        else:
            self.fail("fixture record missing")
        target = io.StringIO(newline="")
        csv.writer(target, delimiter="\t").writerows(rows)
        self.sources[name] = target.getvalue()

    def copy_row(self, table, source_id, new_id, changes):
        filename = table + ".tsv"
        rows = list(csv.reader(io.StringIO(self.sources[filename]), delimiter="\t"))
        row = next(row.copy() for row in rows[9:] if row and row[0] == str(source_id))
        row[0] = str(new_id)
        for column, value in changes.items():
            row[rows[4].index(column)] = value
        data = io.StringIO()
        csv.writer(data, delimiter="\t").writerow(row)
        self.sources[filename] += data.getvalue()

    def read(self, table, record_id, column):
        rows = list(csv.reader(io.StringIO(self.sources[table + ".tsv"]), delimiter="\t"))
        index = rows[4].index(column)
        return next(row[index] for row in rows[9:] if row and row[0] == str(record_id))

    def attach(self, trigger_id, *condition_ids):
        """把条件追加到触发规则的引用列表，并按组号稳定排序，与服务端的分组要求一致。"""
        ids = json.loads(self.read("BattleSkillTriggerCfg", trigger_id, "condition_ids")) + list(condition_ids)
        self.change("BattleSkillTriggerCfg", trigger_id, "condition_ids", json.dumps(ids))
        self.resort(trigger_id)

    def resort(self, trigger_id):
        ids = json.loads(self.read("BattleSkillTriggerCfg", trigger_id, "condition_ids"))
        ids.sort(key=lambda cid: int(self.read("BattleSkillConditionCfg", cid, "group_id")))
        self.change("BattleSkillTriggerCfg", trigger_id, "condition_ids", json.dumps(ids))

    def test_current_tables(self):
        counts = self.validate()
        self.assertEqual(set(counts), set(VALIDATOR.TABLES))
        self.assertTrue(all(count > 0 for count in counts.values()))

    def test_event_skill_can_exist_without_a_soul_jade(self):
        # 新增一项与魂玉无关的受击回复技能，不改变已有魂玉引用。
        for table, source_id, new_id, changes in (
            ("BattleSkillCfg", 1005, 9998, {"skill_id": "9998", "description": "", "display_source_ids": "[]", "trigger_ids": "[99980]"}),
            ("BattleSkillTriggerCfg", 10050, 99980, {"event_type": EVENT_ON_DAMAGED, "source_skill_ids": "[]",
                                                     "condition_ids": "[]", "effect_ids": "[999801]"}),
            ("BattleSkillEffectCfg", 401, 999801, {}),
        ):
            self.copy_row(table, source_id, new_id, changes)
        self.assertGreater(self.validate()["BattleSkillCfg"], 0)

    def test_equipment_missing_in_item_table(self):
        self.change("BattleEquipCfg", 4001, "id", "9999")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "missing equipment entry in ItemCfg"):
            self.validate()

    def test_essence_must_be_normal_resource(self):
        self.change("LoadoutInitCfg", 1, "essence_item_id", "5001")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "essence_item_id must be a normal resource"):
            self.validate()

    def test_unknown_buff_reference(self):
        self.change("TalentNodeCfg", 1, "buffs", '[{"typ":"buff","id":999,"val":8,"pro":0}]')
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "missing in BuffCfg"):
            self.validate()

    def test_soul_jade_pool_requires_permille_buff(self):
        self.change("SoulJadeLevelCfg", 1, "allowed_attributes", "[201,302]")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "permille BuffCfg"):
            self.validate()

    def test_soul_jade_upgrade_cannot_increase_affixes(self):
        self.change("SoulJadeLevelCfg", 2, "upgrade_permille", "2")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "upgrading cannot change numerical affixes"):
            self.validate()

    def test_skill_levels_share_identity(self):
        # 同一技能的各档位只允许数值不同。
        for column, value in (("name", "改名"), ("skill_type", "2"), ("charge_kind", "5")):
            with self.subTest(column=column), patch.dict(self.sources):
                self.change("BattleSkillCfg", 100102, column, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "differs from other levels|invalid"):
                    self.validate()

    def test_soul_jade_level_skills(self):
        # 档位数量须覆盖全部魂玉等级、首级为技能本身，且每个档位都属于该技能。
        bands = json.loads(self.read("SoulJadeCfg", 5001, "level_skill_ids"))
        for value in (bands[:-1], [110102] + bands[1:], bands[:-1] + [110220], bands[:-1] + [999999]):
            with self.subTest(value=value), patch.dict(self.sources):
                self.change("SoulJadeCfg", 5001, "level_skill_ids", json.dumps(value))
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid innate effect"):
                    self.validate()

    def test_description_placeholder(self):
        self.change("BattleSkillCfg", 1001, "description", "冰爆造成 {value} 和 {value}")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid description placeholder"):
            self.validate()

    def test_soul_jade_pool_excludes_health(self):
        self.change("SoulJadeLevelCfg", 1, "allowed_attributes", "[102,202,302,402]")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "unsupported soul jade attribute"):
            self.validate()

    def test_soul_jade_initial_affix_must_be_valid_at_level_one(self):
        self.change("SoulJadeCfg", 5001, "initial_attribute", "102")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid initial affix"):
            self.validate()

    def test_soul_jade_scaled_hedao_must_fit_record(self):
        self.change("SoulJadeLevelCfg", 20, "refine_max_permille", "214748365")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "scaled hedao value: int32 overflow"):
            self.validate()

    def test_soul_jade_buff_id_matches_attribute(self):
        self.change("BuffCfg", 702, "attr", "8")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "mismatched attribute"):
            self.validate()

    def test_skills_must_match_source_type(self):
        for table, key, column, value, message in (
            ("BattleRoleCfg", 1, "basic_skill_id", "2", "invalid basic skill"),
            ("BattleRoleCfg", 1, "active_skill_ids", "[1101]", "invalid active skill"),
            ("BattleMonsterCfg", 1, "basic_skill_id", "1001", "invalid basic skill"),
            ("BattleMonsterCfg", 1, "active_skill_ids", "[1]", "invalid active skill"),
            ("BattleMonsterCfg", 1, "active_skill_ids", "[1001]", "invalid active skill"),
            ("BattleEquipCfg", 4001, "active_skill_id", "1101", "invalid active skill"),
            ("SoulJadeCfg", 5001, "innate_effect_id", "2", "invalid innate effect"),
            ("SoulJadeCfg", 5001, "level_skill_ids", "[1101]", "invalid innate effect"),
            ("BattleSkillCfg", 1101, "cast_rule", "active", "invalid skill type"),
        ):
            with self.subTest(table=table, column=column), patch.dict(self.sources):
                self.change(table, key, column, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                    self.validate()

    def test_command_skill_registration(self):
        for table, key, column, value, message in (
            ("BattleSkillTriggerCfg", 10, "event_type", VALIDATOR.EVENT_ACTIVE_COMMAND, "command trigger"),
            ("BattleSkillTriggerCfg", 20, "event_type", EVENT_BASIC_HIT, "command trigger"),
            ("BattleSkillTriggerCfg", 11010, "event_type", VALIDATOR.EVENT_ACTIVE_COMMAND, "passive cannot register"),
            ("BattleSkillTriggerCfg", 10, "cooldown_policy", COOLDOWN_MATCH, "command trigger"),
            ("BattleSkillTriggerCfg", 11010, "cooldown_policy", VALIDATOR.COOLDOWN_CAST, "passive cannot register"),
            ("BattleSkillEffectCfg", 201, "effect_type", EFFECT_BREAK_LINE, "invalid command effect"),
            ("BattleSkillEffectCfg", 101, "effect_type", VALIDATOR.EFFECT_STATUS, "invalid command effect"),
        ):
            with self.subTest(table=table, key=key), patch.dict(self.sources):
                self.change(table, key, column, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                    self.validate()

    def test_invalid_skill_enums(self):
        for table, key, field, old_name in (
            ("BattleSkillTriggerCfg", 11010, "event_type", "active_cast"),
            ("BattleSkillTriggerCfg", 10, "cooldown_policy", "cast"),
            ("BattleSkillConditionCfg", 1001001, "condition_type", "charge"),
            ("BattleSkillEffectCfg", 101, "effect_type", "battle_damage"),
        ):
            for value in (-1, 0, max(VALIDATOR.SKILL_ENUMS[field]) + 1, old_name):
                with self.subTest(field=field, value=value), patch.dict(self.sources):
                    self.change(table, key, field, value)
                    message = "invalid integer syntax" if value == old_name else f"invalid {field}"
                    with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                        self.validate()

    def test_event_conditions_share_trigger_across_groups(self):
        # 同组内同时检查目标减益和次数，不同组可以复用次数条件并取反。
        table = "BattleSkillConditionCfg"
        self.copy_row(table, 1009001, 1004004, {})
        self.copy_row(table, 1004004, 1004005, {"group_id": 2, "negate": 1, "value": 3})
        self.attach(10040, 1004004, 1004005)
        self.validate()
        self.change(table, 1004005, "group_id", 1)
        self.resort(10040)
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "duplicate condition"):
            self.validate()

    def test_command_conditions_can_compare_target_health(self):
        # 普攻和主动施法共用目标生命条件，不必新增技能专属枚举。
        for trigger_id in (10, 20):
            self.copy_row("BattleSkillConditionCfg", 1215001, trigger_id * 100 + 2, {})
            self.attach(trigger_id, trigger_id * 100 + 2)
        self.validate()

    def test_charge_requires_one_threshold_per_group(self):
        # 先判断目标生命或是否减速，两组共用同一份积攒进度。
        table = "BattleSkillConditionCfg"
        self.copy_row(table, 1215001, 1001002, {})
        self.copy_row(table, 1004003, 1001003, {"group_id": 2, "negate": 1})
        self.attach(10010, 1001002, 1001003)
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "one charge condition per group"):
            self.validate()
        self.copy_row(table, 1001001, 1001004, {"group_id": 2})
        self.attach(10010, 1001004)
        self.validate()
        self.change(table, 1001004, "group_id", 1)
        self.resort(10010)
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "duplicate condition"):
            self.validate()

    def test_charge_groups_share_threshold_and_gain(self):
        table = "BattleSkillConditionCfg"
        self.copy_row(table, 1001001, 1001002, {"group_id": 2})
        self.attach(10010, 1001002)
        self.validate()
        for field, value in (("value", 4), ("ref_id", 2)):
            with self.subTest(field=field), patch.dict(self.sources):
                self.change(table, 1001002, field, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "inconsistent charge parameters"):
                    self.validate()

    def test_counter_and_trigger_conditions_form_independent_groups(self):
        # 同一触发器的计数条件与触发条件可以使用完全相同的组号与原子条件。
        table = "BattleSkillConditionCfg"
        self.copy_row(table, 1001, 1108002, {"scope": 0})
        self.copy_row(table, 1108002, 1108003, {"scope": 1})
        self.attach(11080, 1108002, 1108003)
        self.validate()
        self.change(table, 1108003, "scope", 0)
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "duplicate condition"):
            self.validate()

    def test_invalid_condition_rows(self):
        for key, field, value, message in (
            (1001, "ref_id", 0, "invalid condition value or reference"),
            (2001, "condition_type", 61, "invalid condition for event"),
            (1001001, "group_id", 0, "invalid condition"),
            (1001001, "scope", 1, "counter condition without counter"),
            (1001001, "condition_type", 1, "invalid condition for event"),
            (1001001, "condition_type", 62, "invalid condition for event"),
            (1001001, "value", 0, "invalid condition value or reference"),
            (1001001, "ref_id", 0, "invalid condition value or reference"),
            (1001001, "negate", 1, "invalid negate"),
            (1001001, "compare", 1, "invalid compare"),
            (1004001, "condition_type", 6, "invalid condition_type"),
            (1004001, "scope", 1, "counter condition without counter"),
            (1009001, "negate", -1, "invalid negate"),
            (1009001, "negate", 2, "invalid negate"),
            (1009001, "compare", 1, "invalid compare"),
            (1009001, "value", 0, "invalid condition value or reference"),
            (1101001, "condition_type", 8, "invalid condition_type"),
            (1101001, "condition_type", 52, "invalid condition_type"),
            (1101001, "condition_type", 1, "redundant always condition"),
            (1101002, "compare", 0, "invalid compare"),
            (1101002, "compare", 7, "invalid compare"),
            (1101002, "scope", 2, "invalid scope"),
            (1101002, "value", -1, "invalid condition value or reference"),
            (1115002, "ref_id", 2, "duplicate condition"),
            (1215001, "value", 1001, "invalid condition value or reference"),
        ):
            with self.subTest(key=key, field=field, value=value), patch.dict(self.sources):
                self.change("BattleSkillConditionCfg", key, field, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                    self.validate()
        # 同一条件行被其他时机的规则引用时，按引用方的时机重新判定。
        for trigger, condition, message in ((10120, 1004001, "invalid condition for event"), (10040, 1012001, "insufficient combo sources")):
            with self.subTest(trigger=trigger, condition=condition), patch.dict(self.sources):
                self.attach(trigger, condition)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                    self.validate()

    def test_invalid_counter_for_trigger(self):
        for key, value in ((10, 1), (10010, 1), (10040, 1), (11010, 5), (21120, -1)):
            with self.subTest(trigger=key, counter=value), patch.dict(self.sources):
                self.change("BattleSkillTriggerCfg", key, "counter_type", value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid counter_type"):
                    self.validate()

    def test_trigger_only_conditions_cannot_filter_counters(self):
        for trigger, row in ((11110, 1111002), (11180, 1118001)):
            with self.subTest(trigger=trigger), patch.dict(self.sources):
                self.change("BattleSkillTriggerCfg", trigger, "counter_type", 1)
                self.change("BattleSkillConditionCfg", row, "scope", 1)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "only allowed in trigger scope"):
                    self.validate()

    def test_cast_groups_must_share_the_same_window(self):
        table = "BattleSkillConditionCfg"
        self.copy_row(table, 1118001, 1118002, {"group_id": 2})
        self.attach(11180, 1118002)
        self.validate()
        self.change(table, 1118002, "value", 2001)
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "inconsistent cast window"):
            self.validate()

    def test_generic_effect_layout(self):
        for column, value in (("param_keys", "defense,duration_ms"), ("target_rule", "9"), ("coefficient", "100"), ("effect_type", "76")):
            with self.subTest(column=column), patch.dict(self.sources):
                self.change("BattleSkillEffectCfg", 210701, column, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid generic effect|invalid effect_type"):
                    self.validate()

    def test_unreferenced_rows_are_rejected(self):
        for table, source, new_id, message in (
            ("BattleSkillConditionCfg", 1001001, 9999001, "unreferenced condition"),
            ("BattleSkillEffectCfg", 101, 999901, "unreferenced effect"),
            ("BattleSkillTriggerCfg", 10, 99990, "unreferenced trigger"),
        ):
            with self.subTest(table=table), patch.dict(self.sources):
                self.copy_row(table, source, new_id, {})
                with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                    self.validate()

    def test_invalid_window_duration_or_scope(self):
        for params in ("[0,1]", "[100,0]", "[100,3]"):
            with self.subTest(params=params), patch.dict(self.sources):
                self.change("BattleSkillEffectCfg", 110202, "params", params)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid window parameters"):
                    self.validate()

    def test_skill_references_must_resolve(self):
        for table, key, column, value, message in (
            ("BattleSkillTriggerCfg", 10050, "source_skill_ids", "[9999]", "invalid source skill"),
            ("BattleSkillTriggerCfg", 10050, "source_skill_ids", "[1001,1001]", "invalid source skill"),
            ("BattleSkillCfg", 1001, "trigger_ids", "[99999]", "invalid trigger_ids"),
            ("BattleSkillCfg", 1001, "trigger_ids", "[]", "invalid trigger_ids"),
            ("BattleSkillTriggerCfg", 10010, "condition_ids", "[9999]", "invalid condition_ids"),
            ("BattleSkillTriggerCfg", 60, "effect_ids", "[601,601]", "invalid effect_ids"),
            ("BattleSkillTriggerCfg", 10010, "effect_ids", "[99999]", "invalid effect_ids"),
            ("BattleSkillEffectCfg", 100301, "status_id", "9999", "missing status"),
            ("BattleSkillEffectCfg", 110101, "param_keys", "defense,defense", "invalid effect parameter"),
        ):
            with self.subTest(table=table, column=column), patch.dict(self.sources):
                self.change(table, key, column, value)
                with self.assertRaisesRegex(VALIDATOR.ConfigError, message):
                    self.validate()

    def test_soul_jade_rejects_old_candidates(self):
        for column in ("branch_a", "branch_b"):
            with self.subTest(column=column):
                self.change("SoulJadeCfg", 5001, column, "1201")
                with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid branch"):
                    self.validate()
                self.change("SoulJadeCfg", 5001, column, "0")

    def test_soul_jade_effect_needs_a_separate_source(self):
        self.change("BattleSkillTriggerCfg", 10050, "source_skill_ids", "[1005]")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid source skill"):
            self.validate()

    def test_soul_jade_innate_must_be_unique(self):
        self.change("SoulJadeCfg", 5002, "innate_effect_id", "1101")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid innate effect"):
            self.validate()

    def test_talent_cycle(self):
        self.change("TalentNodeCfg", 1, "parent_id", "4")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "cyclic prerequisite"):
            self.validate()

    def test_negative_material_cost(self):
        self.change("SoulJadeLevelCfg", 1, "upgrade_cost", "-1")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "invalid material cost"):
            self.validate()

    def test_array_boolean_is_not_an_integer(self):
        self.change("SoulJadeLevelCfg", 1, "allowed_attributes", "[true,202,302,402]")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "expected int32"):
            self.validate()

    def test_int32_overflow(self):
        self.change("SoulJadeCfg", 5001, "initial_permille", "2147483648")
        with self.assertRaisesRegex(VALIDATOR.ConfigError, "int32 overflow"):
            self.validate()


if __name__ == "__main__":
    unittest.main()
