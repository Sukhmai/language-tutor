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

For another language, pass --language and (if the reference artifacts are not
in data/) --artifact-dir, e.g. after backend/scripts/build_english_reference.py:

    python scripts/build_probe_lexicon.py --language en --target-language es \
        --artifact-dir ../backend/tmp/reference
"""

import argparse
import csv
import re
from pathlib import Path

try:  # run as a script (scripts/ on sys.path) or imported as scripts.* in tests
    from sense_pointers import has_definition
except ImportError:
    from scripts.sense_pointers import has_definition

DEFAULT_ARTIFACT_DIR = Path(__file__).resolve().parent.parent.parent / "data"

# Subtitle-derived reference data can carry dictionary entries that are not
# test-worthy words: ordinals and other digit tokens, dotted abbreviations
# ("m.", "p."), and stray letters. Each language keeps its real one-letter
# words: English "a"/"i", Spanish "a"/"e"/"o"/"u"/"y" (Spanish "x", "q", "t"
# are texting shorthand, not words). French and Italian have real
# single-letter words beyond the vowels, so they only drop digits and dots.
NON_LEXICAL_FILTERS = {
    "en": re.compile(r"\d|\.|^[b-hj-z]$"),
    "es": re.compile(r"\d|\.|^[b-df-np-tv-xz]$"),
    "fr": re.compile(r"\d|\."),
    "de": re.compile(r"\d|\."),
    "it": re.compile(r"\d|\."),
}


def artifact_paths(language: str, target_language: str, artifact_dir: Path) -> tuple[Path, Path, Path]:
    """(frequency csv, senses csv, output csv). The Spanish->English sense file
    keeps its historical unprefixed name; other pairs use <src>_<tgt>_."""
    senses_name = (
        "es_lemma_senses.csv"
        if (language, target_language) == ("es", "en")
        else f"{language}_{target_language}_lemma_senses.csv"
    )
    return (
        artifact_dir / f"{language}_lemma_freq.csv",
        artifact_dir / senses_name,
        artifact_dir / f"{language}_probe_lexemes.csv",
    )


def load_lexical_lemmas(
    senses_csv_path: Path, language: str, gloss_language: str
) -> tuple[set[str], set[str], set[str]]:
    """Returns (eligible, proper_only, undefined) lemmas from the validated
    senses file.

    A lemma is eligible when it has a non-PROPN POS, passes the language's
    non-lexical filter, and its primary lexeme -- the one the probe reveals
    and Word Storm shows -- has at least one sense that defines it rather
    than pointing at another entry ("past participle of desaparecer",
    "abbreviation of por"; see sense_pointers.py). "undefined" are the
    lemmas dropped for that last reason alone."""
    all_pos: dict[str, set[str]] = {}
    senses: dict[tuple[str, str], list[str]] = {}
    primary_pos: dict[str, str] = {}
    with senses_csv_path.open(newline="", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        required = {"lemma", "pos", "translation", "is_primary_lemma"}
        if not required.issubset(reader.fieldnames or set()):
            raise ValueError(f"{senses_csv_path} must contain {sorted(required)}")
        for row in reader:
            lemma = (row.get("lemma") or "").strip()
            pos = (row.get("pos") or "").strip()
            if lemma and pos:
                all_pos.setdefault(lemma, set()).add(pos)
                senses.setdefault((lemma, pos), []).append(row.get("translation") or "")
                if row.get("is_primary_lemma") == "1":
                    primary_pos[lemma] = pos

    non_lexical = NON_LEXICAL_FILTERS.get(language)
    lexical = {
        lemma
        for lemma, pos_tags in all_pos.items()
        if pos_tags - {"PROPN"} and not (non_lexical and non_lexical.search(lemma))
    }
    undefined = {
        lemma for lemma in lexical
        if lemma in primary_pos and not has_definition(senses[(lemma, primary_pos[lemma])], gloss_language)
    }
    proper_only = {lemma for lemma, pos_tags in all_pos.items() if pos_tags == {"PROPN"}}
    return lexical - undefined, proper_only, undefined


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("--language", default="es")
    parser.add_argument("--target-language", default="en")
    parser.add_argument("--artifact-dir", type=Path, default=DEFAULT_ARTIFACT_DIR)
    args = parser.parse_args()
    freq_csv_path, senses_csv_path, output_path = artifact_paths(
        args.language, args.target_language, args.artifact_dir
    )

    eligible, proper_only, undefined = load_lexical_lemmas(
        senses_csv_path, args.language, args.target_language
    )
    print(f"Loaded {len(eligible)} dictionary-validated non-PROPN lemmas "
          f"({len(undefined)} more have only pointer senses)")

    included = 0
    excluded_proper = 0
    excluded_unvalidated = 0
    excluded_undefined = 0
    output_path.parent.mkdir(parents=True, exist_ok=True)
    with freq_csv_path.open(newline="", encoding="utf-8") as source, output_path.open(
        "w", newline="", encoding="utf-8"
    ) as output:
        reader = csv.DictReader(source)
        if "lemma" not in (reader.fieldnames or []):
            raise ValueError(f"{freq_csv_path} must contain a lemma column")
        writer = csv.writer(output)
        writer.writerow(["lemma", "rank"])
        for row in reader:
            lemma = (row.get("lemma") or "").strip()
            if lemma in eligible:
                included += 1
                writer.writerow([lemma, included])
            elif lemma in proper_only:
                excluded_proper += 1
            elif lemma in undefined:
                excluded_undefined += 1
            else:
                excluded_unvalidated += 1

    print(f"Wrote {included} probe lexemes to {output_path}")
    print(f"Excluded {excluded_proper} proper-name-only, {excluded_undefined} pointer-only "
          f"and {excluded_unvalidated} unvalidated or non-lexical lemmas")


if __name__ == "__main__":
    main()
