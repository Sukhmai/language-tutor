import json
from pathlib import Path
from unittest import TestCase

from scripts.build_sense_dict import (
    clean_gloss,
    extract_senses,
    is_nonlemma_entry,
    restrict_to_target_lemmas,
)


FIXTURE_PATH = Path(__file__).parent / "testdata" / "sense_entries.jsonl"


def load_fixtures() -> dict[str, dict]:
    with FIXTURE_PATH.open(encoding="utf-8") as f:
        entries = [json.loads(line) for line in f if line.strip()]
    return {entry.pop("case"): entry for entry in entries}


class BuildSenseDictTest(TestCase):
    def test_lexical_gender_counterparts_are_not_inflections(self):
        entry = load_fixtures()["novia_noun"]

        self.assertFalse(is_nonlemma_entry(entry))
        self.assertEqual(
            extract_senses(entry),
            [
                "girlfriend",
                "fiancée",
                "bride (wedding)",
                "a type of sweet roll (El Salvador)",
            ],
        )

    def test_nonlemma_entries_are_dropped_without_harming_same_spelling_lemma(self):
        fixtures = load_fixtures()

        self.assertEqual(extract_senses(fixtures["banco_noun"]), ["bank", "bench"])
        for name in ("novia_verb_form", "banco_verb_form", "novias_plural", "alta_adjective_form"):
            with self.subTest(name=name):
                self.assertTrue(is_nonlemma_entry(fixtures[name]))
                self.assertEqual(extract_senses(fixtures[name]), [])

    def test_qualifiers_are_preserved(self):
        self.assertEqual(
            clean_gloss("(El Salvador) a type of sweet roll"),
            "a type of sweet roll (El Salvador)",
        )

    def test_restrict_to_target_lemmas_removes_normalized_variant_senses(self):
        senses = {
            ("tí", "PRON"): ["misspelling of ti"],
            ("tú", "PRON"): ["you"],
        }
        first_pos = {"tí": "PRON", "tú": "PRON"}

        restrict_to_target_lemmas(senses, first_pos, {"tú"})

        self.assertEqual(senses, {("tú", "PRON"): ["you"]})
        self.assertEqual(first_pos, {"tú": "PRON"})
