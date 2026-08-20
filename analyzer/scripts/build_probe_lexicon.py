"""One-off offline script: builds data/es_probe_lexemes.csv.

Builds the lexical population for the Yes/No vocabulary probe. This is kept
separate from data/es_lemma_freq.csv: OpenSubtitles frequency is useful for
ranking and annotating text, but it contains proper names and subtitle noise
that must not become test items or be bulk-saved as inferred vocabulary.

The existing Kaikki/Wiktionary-derived sense artifact supplies the eligibility
decision. A frequency lemma is included only when it has at least one
dictionary-validated POS other than PROPN. A lemma with both a common-word and
proper-name sense stays eligible (for example, a lexical word also used as a
name); a lemma whose only senses are names/proper nouns is excluded. Lemmas
with no validated sense are also excluded rather than guessed at.

The output rank is deliberately recomputed densely after filtering. Probe
difficulty is log(probe_rank), so retaining the frequency dictionary's sparse
ranks would leave names distorting the difficulty scale and break alignment
with generated pseudowords.

Run after build_frequency_dict.py and build_sense_dict.py, then regenerate
pseudowords from this output:

    python scripts/build_probe_lexicon.py
    python scripts/build_pseudoword_dict.py
"""

import csv
from pathlib import Path

FREQ_CSV_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_lemma_freq.csv"
SENSES_CSV_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_lemma_senses.csv"
OUTPUT_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_probe_lexemes.csv"


def load_lexical_lemmas() -> tuple[set[str], set[str]]:
    """Returns (eligible, proper_only) lemmas from the validated senses file."""
    all_pos: dict[str, set[str]] = {}
    with SENSES_CSV_PATH.open(newline="", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        required = {"lemma", "pos"}
        if not required.issubset(reader.fieldnames or set()):
            raise ValueError(f"{SENSES_CSV_PATH} must contain {sorted(required)}")
        for row in reader:
            lemma = (row.get("lemma") or "").strip()
            pos = (row.get("pos") or "").strip()
            if lemma and pos:
                all_pos.setdefault(lemma, set()).add(pos)

    eligible = {lemma for lemma, pos_tags in all_pos.items() if pos_tags - {"PROPN"}}
    proper_only = {lemma for lemma, pos_tags in all_pos.items() if pos_tags == {"PROPN"}}
    return eligible, proper_only


def main() -> None:
    eligible, proper_only = load_lexical_lemmas()
    print(f"Loaded {len(eligible)} dictionary-validated non-PROPN lemmas")

    included = 0
    excluded_proper = 0
    excluded_unvalidated = 0
    OUTPUT_PATH.parent.mkdir(parents=True, exist_ok=True)
    with FREQ_CSV_PATH.open(newline="", encoding="utf-8") as source, OUTPUT_PATH.open(
        "w", newline="", encoding="utf-8"
    ) as output:
        reader = csv.DictReader(source)
        if "lemma" not in (reader.fieldnames or []):
            raise ValueError(f"{FREQ_CSV_PATH} must contain a lemma column")
        writer = csv.writer(output)
        writer.writerow(["lemma", "rank"])
        for row in reader:
            lemma = (row.get("lemma") or "").strip()
            if lemma in eligible:
                included += 1
                writer.writerow([lemma, included])
            elif lemma in proper_only:
                excluded_proper += 1
            else:
                excluded_unvalidated += 1

    print(f"Wrote {included} probe lexemes to {OUTPUT_PATH}")
    print(f"Excluded {excluded_proper} proper-name-only and {excluded_unvalidated} unvalidated lemmas")


if __name__ == "__main__":
    main()
