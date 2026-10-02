import unittest

from scripts.build_english_reference import extract_spanish_senses


class SpanishSenseExtractionTest(unittest.TestCase):
    def test_keeps_distinct_spanish_glosses(self):
        entry = {
            "senses": [
                {"glosses": ["trabajo"]},
                {"glosses": ["Trabajo."]},
                {"glosses": ["esfuerzo"]},
            ]
        }
        self.assertEqual(extract_spanish_senses(entry), ["trabajo", "esfuerzo"])

    def test_excludes_inflected_forms_and_rare_entries(self):
        entry = {
            "senses": [
                {"glosses": ["Pasado simple de trabajar"]},
                {"glosses": ["arcaísmo"], "tags": ["archaic"]},
                {"glosses": ["trabajar"], "form_of": [{"word": "work"}]},
                {"glosses": ["trabajo"]},
            ]
        }
        self.assertEqual(extract_spanish_senses(entry), ["trabajo"])


if __name__ == "__main__":
    unittest.main()
