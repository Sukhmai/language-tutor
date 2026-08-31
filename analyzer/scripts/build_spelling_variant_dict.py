"""Builds data/es_spelling_variants.csv from the generated sense dictionary.

This is an intentionally conservative spelling-normalization artifact. It
keeps only a lemma whose *every* retained sense is "misspelling of X" and
whose X is one unambiguous, single-word Spanish surface. The frequency
builder consumes it before spaCy runs, so ``tí`` is analyzed exactly like
``ti`` rather than becoming a separate high-frequency lemma.

Run this after build_sense_dict.py, then rerun build_frequency_dict.py and
the downstream lexeme/sense builders. The first run of a new language is a
bootstrap: frequency -> senses -> variants -> normalized frequency.
"""

import csv
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
from spelling_variants import (  # noqa: E402
    load_variants,
    variants_from_senses,
    write_runtime_variants,
    write_variants,
)


DATA_DIR = Path(__file__).resolve().parent.parent.parent / "data"
SENSES_PATH = DATA_DIR / "es_lemma_senses.csv"
OUTPUT_PATH = DATA_DIR / "es_spelling_variants.csv"
RUNTIME_OUTPUT_PATH = Path(__file__).resolve().parent.parent / "es_spelling_variants.py"


def main() -> None:
    with SENSES_PATH.open(newline="", encoding="utf-8") as f:
        detected = variants_from_senses(list(csv.DictReader(f)))

    # After normalized frequencies are rebuilt, their variant lemmas are no
    # longer in es_lemma_senses.csv. Keep the prior generated map so a later
    # --from-csv sense refresh cannot accidentally erase the runtime rules.
    variants = load_variants(OUTPUT_PATH)
    variants.update(detected)
    write_variants(OUTPUT_PATH, variants)
    write_runtime_variants(RUNTIME_OUTPUT_PATH, variants)
    print(
        f"Wrote {len(variants)} safe spelling-variant mappings to {OUTPUT_PATH} "
        f"and {RUNTIME_OUTPUT_PATH}"
    )


if __name__ == "__main__":
    main()
