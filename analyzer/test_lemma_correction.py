from types import SimpleNamespace
from unittest import TestCase
from unittest.mock import patch

from lemma_correction import _parse_readings, correct_annotations


class LemmaCorrectionTest(TestCase):
    def test_parser_keeps_all_readings_and_first_morpheme(self):
        readings = _parse_readings(
            "son<n><m><sg>/ser<vbser><pri><p3><pl>"
        )

        self.assertEqual([(r.lemma, r.pos) for r in readings], [
            ("son", "NOUN"),
            ("ser", "VERB"),
        ])

        compound = _parse_readings("a<pr>+el<det><def><m><sg>")
        self.assertEqual([(r.lemma, r.pos) for r in compound], [("a", "ADP")])

    def test_annotation_uses_compatible_reading_and_repairs_unambiguous_pos(self):
        surfaces = [
            "son", "era", "estado", "sea", "vámonos", "contigo", "al", "del",
            "hay", "decir", "mucho",
        ]
        output = "\n".join([
            "^son/son<n><m><sg>/ser<vbser><pri><p3><pl>$",
            "^era/era<n><f><sg>/ser<vbser><pii><p3><sg>/ser<vbser><pii><p1><sg>$",
            "^estado/estado<n><m><sg>/estar<vblex><pp><m><sg>$",
            "^sea/ser<vbser><prs><p3><sg>/ser<vbser><prs><p1><sg>/ser<vbser><imp><p3><sg>$",
            "^vámonos/ir<vblex><imp><p1><pl>+prpers<prn><enc><p1><mf><pl>$",
            "^contigo/con<pr>+ti<prn><tn><p2><mf><sg>$",
            "^al/a<pr>+el<det><def><m><sg>$",
            "^del/de<pr>+el<det><def><m><sg>$",
            "^hay/hay<vblex><pri><p3><sg>$",
            "^decir/decir<vblex><inf>$",
            "^mucho/mucho<adv>/mucho<det><qnt><m><sg>$",
        ])

        with patch(
            "lemma_correction.subprocess.run",
            return_value=SimpleNamespace(stdout=output),
        ):
            lemmas, pos = correct_annotations(
                surfaces,
                ["AUX", "AUX", "AUX", "NOUN", "NOUN", "PROPN", "ADP", "ADP", "AUX", "NOUN", "PRON"],
                ["son", "era", "estado", "sea", "vámonos", "contigo", "al", "del", "hay", "decir", "mucho"],
            )

        self.assertEqual(lemmas, [
            "ser", "ser", "estar", "ser", "ir", "con", "a", "de", "haber", "decir", "mucho",
        ])
        self.assertEqual(pos, [
            "AUX", "AUX", "AUX", "VERB", "VERB", "ADP", "ADP", "ADP", "AUX", "VERB", "PRON",
        ])
