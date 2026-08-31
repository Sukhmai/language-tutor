from unittest import TestCase

from spelling_variants import canonical_target, normalize_text, variants_from_senses


class SpellingVariantsTest(TestCase):
    def test_extracts_only_unambiguous_single_word_misspellings(self):
        variants = variants_from_senses([
            {"lemma": "tí", "translation": "misspelling of ti"},
            {"lemma": "aqui", "translation": "misspelling of aquí"},
            {"lemma": "osea", "translation": "misspelling of ósea"},
            {"lemma": "osea", "translation": "misspelling of o sea"},
            {"lemma": "hecho", "translation": "done"},
            {"lemma": "hecho", "translation": "misspelling of echo"},
            {"lemma": "aver", "translation": "misspelling of a ver"},
        ])

        self.assertEqual(variants, {"tí": "ti", "aqui": "aquí"})

    def test_rejects_parenthetical_and_multiword_targets(self):
        self.assertIsNone(canonical_target("misspelling of mi (Greek letter mu)"))
        self.assertIsNone(canonical_target("misspelling of en serio"))

    def test_normalizes_analyzer_input_but_not_punctuation_or_boundaries(self):
        self.assertEqual(
            normalize_text("Tí, tambien.", {"tí": "ti", "tambien": "también"}),
            "ti, también.",
        )
