from unittest import TestCase

from scripts.build_sense_dict import restrict_to_target_lemmas


class BuildSenseDictTest(TestCase):
    def test_restrict_to_target_lemmas_removes_normalized_variant_senses(self):
        senses = {
            ("tí", "PRON"): ["misspelling of ti"],
            ("tú", "PRON"): ["you"],
        }
        first_pos = {"tí": "PRON", "tú": "PRON"}

        restrict_to_target_lemmas(senses, first_pos, {"tú"})

        self.assertEqual(senses, {("tú", "PRON"): ["you"]})
        self.assertEqual(first_pos, {"tú": "PRON"})
