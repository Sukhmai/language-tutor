from unittest import TestCase, skipUnless

try:
    import numpy as np
except ImportError:  # numpy ships with spacy/torch in the real image
    np = None


@skipUnless(np is not None, "numpy not installed")
class IntonationSimilarityTest(TestCase):
    def setUp(self):
        from server import _intonation_similarity

        self._score = _intonation_similarity

    def test_identical_contour_scores_high(self):
        contour = np.sin(np.linspace(0, np.pi, 60))
        self.assertGreater(self._score(contour, contour.copy()), 99)

    def test_same_shape_different_length_still_matches(self):
        rising = np.linspace(-4, 4, 40)
        rising_short = np.linspace(-4, 4, 12)
        self.assertGreater(self._score(rising, rising_short), 95)

    def test_inverted_contour_floors_at_zero(self):
        rising = np.linspace(-4, 4, 50)
        falling = np.linspace(4, -4, 50)
        self.assertEqual(self._score(rising, falling), 0.0)

    def test_flat_contour_scores_zero(self):
        flat = np.zeros(50)
        rising = np.linspace(-4, 4, 50)
        self.assertEqual(self._score(flat, rising), 0.0)

    def test_resample_returns_fixed_length_monotonic(self):
        from server import _resample_contour

        out = _resample_contour(np.linspace(-6, 6, 40))
        self.assertEqual(len(out), 128)
        self.assertTrue(np.all(np.diff(out) >= 0))
