"""One-off offline script: builds data/es_lemma_freq.csv.

Downloads hermitdave/FrequencyWords' es_50k.txt (word-form frequency counts
from OpenSubtitles, MIT licensed) and lemmatizes each word-form with the
same pipeline used at runtime (analyzer/server.py): spaCy for POS/lemma,
corrected via lemma_correction.correct_annotations for all word-like forms
Apertium's morphological analyzer recognizes. Using the same pipeline
here as at runtime avoids lemma-key mismatches between the frequency
dictionary and live analysis.

Unlike server.py, this script also validity-filters the *fallback* lemma
(spaCy's own guess, used whenever Apertium doesn't recognize the surface
form) against Apertium's Spanish dictionary headword list -- if it's not a
real word, the whole word-form is dropped from the frequency count rather
than kept as a bogus high-frequency entry. This is deliberately narrower
than validating every lemma in the list: it only applies to the exact
population lemma_correction.is_correction_candidate identifies as
higher-risk (verbs/auxiliaries, or anything already showing the
clitic-artifact signature) -- content words spaCy lemmatizes fine on their
own are never sent through this filter, so real vocabulary outside
Apertium's ~27k-lemma dictionary isn't lost. See lemma_correction.py for
the full rationale on why spaCy's lemmatizer needs this correction in the
first place.

Must be run where both spaCy's es_core_news_md and Apertium's lt-proc/
apertium-eng-spa are installed -- i.e. inside the analyzer image, not a
bare local venv. From the repo root, after `docker compose build analyzer`:

    docker run --rm -v "$(pwd):/repo" -w /repo/analyzer \\
        language-tutor-analyzer python scripts/build_frequency_dict.py

Only needs to be re-run if the source corpus, spaCy model, or Apertium
dictionary version changes. When data/es_spelling_variants.csv exists (built
by build_spelling_variant_dict.py after the first sense build), its safe
dictionary-backed mappings are applied before tagging. The output CSV is
checked into git; nothing at runtime depends on this script.
"""

import csv
import sys
import urllib.request
import xml.etree.ElementTree as ET
from collections import defaultdict
from pathlib import Path

import spacy

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
from lemma_correction import correct_annotations, is_correction_candidate  # noqa: E402
from spelling_variants import load_variants  # noqa: E402

SOURCE_URL = "https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018/es/es_50k.txt"
MONODIX_URL = "https://raw.githubusercontent.com/apertium/apertium-eng-spa/master/apertium-eng-spa.spa.dix"
OUTPUT_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_lemma_freq.csv"
VARIANT_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_spelling_variants.csv"


def load_valid_lemmas() -> set[str]:
    """Single-word headwords from Apertium's Spanish monolingual dictionary
    -- used only to validity-filter the spaCy fallback path (see module
    docstring), not as the primary lemma source."""
    print(f"Downloading {MONODIX_URL} ...")
    with urllib.request.urlopen(MONODIX_URL) as resp:
        root = ET.fromstring(resp.read())
    section = root.find(".//section[@id='main']")
    return {
        e.get("lm").lower()
        for e in section.findall("e")
        if e.get("lm") and " " not in e.get("lm")
    }


def main() -> None:
    print(f"Downloading {SOURCE_URL} ...")
    with urllib.request.urlopen(SOURCE_URL) as resp:
        lines = resp.read().decode("utf-8").splitlines()

    word_counts: list[tuple[str, int]] = []
    for line in lines:
        parts = line.strip().split()
        if len(parts) != 2:
            continue
        word, count = parts
        word_counts.append((word, int(count)))
    print(f"Loaded {len(word_counts)} word-form entries")

    valid_lemmas = load_valid_lemmas()
    print(f"Loaded {len(valid_lemmas)} valid lemmas from Apertium's monodix")

    print("Loading es_core_news_md ...")
    nlp = spacy.load("es_core_news_md", disable=["parser", "ner"])

    variants = load_variants(VARIANT_PATH)
    if variants:
        print(f"Normalizing {len(variants)} dictionary-backed spelling variants")
    else:
        print("No spelling-variant map found; building unnormalized bootstrap frequencies")

    # Normalize only the analysis input. The source count remains attached to
    # the entry, so a variant's occurrences aggregate into the canonical
    # lemma rather than being discarded.
    words = [variants.get(w.lower(), w) for w, _ in word_counts]
    counts = [c for _, c in word_counts]

    print("Tagging with spaCy ...")
    spacy_lemmas: list[str] = []
    pos_tags: list[str] = []
    for doc in nlp.pipe(words, batch_size=256):
        if len(doc) == 0:
            spacy_lemmas.append("")
            pos_tags.append("")
            continue
        spacy_lemmas.append(doc[0].lemma_.lower())
        pos_tags.append(doc[0].pos_)

    candidate_idx = [
        i for i in range(len(words)) if is_correction_candidate(pos_tags[i], words[i], spacy_lemmas[i])
    ]
    print(f"Resolving {len(words)} word-forms via Apertium readings ...")
    final_lemmas, _ = correct_annotations(words, pos_tags, spacy_lemmas)

    dropped = set()
    for idx in candidate_idx:
        if final_lemmas[idx] not in valid_lemmas:
            dropped.add(idx)
    print(f"Dropped {len(dropped)} word-forms with no trustworthy lemma")

    lemma_totals: dict[str, int] = defaultdict(int)
    for i, (lemma, count) in enumerate(zip(final_lemmas, counts)):
        if i in dropped or not lemma:
            continue
        lemma_totals[lemma] += count

    print(f"Aggregated into {len(lemma_totals)} lemmas")

    OUTPUT_PATH.parent.mkdir(parents=True, exist_ok=True)
    with OUTPUT_PATH.open("w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["lemma", "frequency"])
        for lemma, total in sorted(lemma_totals.items(), key=lambda kv: -kv[1]):
            writer.writerow([lemma, total])

    print(f"Wrote {OUTPUT_PATH}")


if __name__ == "__main__":
    main()
