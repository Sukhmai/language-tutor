from unittest import TestCase

from scripts.sense_pointers import (
    has_definition,
    is_pointer_gloss,
    order_senses,
    pointer_kind,
    resolve_pointers,
)


class PointerGlossTest(TestCase):
    def test_english_pointers(self):
        for gloss in [
            "past participle of desaparecer",
            "abbreviation of por. Compare English 4. (text messaging, Internet slang)",
            "alternative form of 3ª",
            "(Spain) alternative spelling of ginkgo",
            "short for televisión",
            "superlative degree of bueno (“good”)",
        ]:
            with self.subTest(gloss=gloss):
                self.assertTrue(is_pointer_gloss(gloss, "en"))

    def test_real_definitions(self):
        for gloss in [
            "dead",
            "a type of fish",
            "piece of bread",
            "short of breath",
            "the act of leaving",
            "abbreviation of segundo; 2nd",
            "female equivalent of novio, girlfriend",
            "diminutive of palo: small stick",
        ]:
            with self.subTest(gloss=gloss):
                self.assertFalse(is_pointer_gloss(gloss, "en"))

    def test_quoted_meaning_is_a_definition(self):
        self.assertFalse(is_pointer_gloss("ellipsis of bajón de electricidad (“power outage”)", "en"))
        self.assertIsNone(pointer_kind("female equivalent of camarero (“waiter”)", "en"))
        # Defined, so lemma "q" is left to the stray-letter filter instead.
        self.assertFalse(is_pointer_gloss("abbreviation of que (“that”) (Internet slang)", "en"))
        # Inflections quote the base word's meaning, not this word's.
        self.assertTrue(is_pointer_gloss("plural of gafa (“lens”)", "en"))

    def test_other_gloss_languages(self):
        self.assertTrue(is_pointer_gloss("Grafía alternativa de valour.", "es"))
        self.assertEqual(pointer_kind("Hipocorístico del nombre inglés Richard", "es"), "derived")
        self.assertTrue(is_pointer_gloss("Variante orthographique de love (amour).", "fr"))
        self.assertFalse(is_pointer_gloss("Variante du poker.", "fr"))
        self.assertTrue(is_pointer_gloss("Kurzform von ski pole", "de"))
        self.assertFalse(is_pointer_gloss("Synonym für einen an Technik interessierten Menschen", "de"))
        self.assertTrue(is_pointer_gloss("variante grafica di minimize", "it"))
        # No phrase list: nothing is a pointer.
        self.assertFalse(is_pointer_gloss("past participle of x", "xx"))

    def test_derived_pointers_keep_their_place_but_are_not_quizzable(self):
        glosses = ["female equivalent of capitán", "captain's wife"]
        self.assertEqual(pointer_kind(glosses[0], "en"), "derived")
        self.assertEqual(order_senses(glosses, "en"), glosses)
        self.assertTrue(has_definition(glosses, "en"))
        self.assertFalse(has_definition(["diminutive of gato"], "en"))

    def test_chat_shorthand_is_not_a_definition(self):
        self.assertFalse(has_definition(["mamá (Internet slang, text messaging)"], "en"))
        self.assertFalse(has_definition(["abbreviation of que (“that”) (Internet slang)"], "en"))
        self.assertTrue(has_definition(["mother", "mamá (Internet slang)"], "en"))

    def test_order_and_definition(self):
        glosses = ["past participle of perder", "lost", "alternative form of extraviado"]
        self.assertEqual(order_senses(glosses, "en"), ["lost", "past participle of perder", "alternative form of extraviado"])
        self.assertTrue(has_definition(glosses, "en"))
        self.assertFalse(has_definition(["past participle of desaparecer"], "en"))


class ResolvePointersTest(TestCase):
    def test_variants_and_gender_equivalents_inherit_the_target(self):
        senses = {
            ("quizá", "ADV"): ["perhaps", "maybe"],
            ("quizás", "ADV"): ["alternative form of quizá"],
            ("médico", "NOUN"): ["doctor, physician"],
            ("médica", "NOUN"): ["female equivalent of médico"],
            ("vídeo", "NOUN"): ["alternative form of video (only form used in Spain)"],
            ("video", "NOUN"): ["video"],
        }
        self.assertEqual(resolve_pointers(senses, "en"), 3)
        self.assertEqual(senses[("quizás", "ADV")], ["perhaps", "maybe", "alternative form of quizá"])
        self.assertEqual(senses[("médica", "NOUN")], ["doctor, physician", "female equivalent of médico"])
        self.assertEqual(senses[("vídeo", "NOUN")][0], "video")
        # Idempotent: a resolved lexeme now has a definition.
        self.assertEqual(resolve_pointers(senses, "en"), 0)

    def test_gender_equivalent_inherits_even_with_other_senses(self):
        senses = {
            ("presidente", "NOUN"): ["president"],
            ("presidenta", "NOUN"): ["female equivalent of presidente", "president's wife"],
        }
        self.assertEqual(resolve_pointers(senses, "en"), 1)
        self.assertEqual(senses[("presidenta", "NOUN")],
                         ["president", "female equivalent of presidente", "president's wife"])
        self.assertEqual(resolve_pointers(senses, "en"), 0)

    def test_unresolvable_pointers_are_left_alone(self):
        senses = {
            ("perder", "VERB"): ["to lose"],
            ("perdido", "VERB"): ["past participle of perder"],
            ("gato", "NOUN"): ["cat"],
            ("gatito", "NOUN"): ["diminutive of gato"],
            ("aqui", "ADV"): ["misspelling of aquí"],
            ("aquí", "ADV"): ["here"],
            ("sr", "NOUN"): ["alternative form of Sr. (proscribed)"],
            ("zz", "NOUN"): ["alternative form of yy"],
            ("yy", "NOUN"): ["alternative form of zz"],
        }
        before = {k: list(v) for k, v in senses.items()}
        self.assertEqual(resolve_pointers(senses, "en"), 0)
        self.assertEqual(senses, before)

    def test_other_gloss_language(self):
        senses = {("color", "NOUN"): ["Color."], ("colour", "NOUN"): ["Grafía alternativa de color."]}
        self.assertEqual(resolve_pointers(senses, "es"), 1)
        self.assertEqual(senses[("colour", "NOUN")][0], "Color.")
