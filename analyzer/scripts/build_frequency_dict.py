"""One-off offline script: builds data/es_lemma_freq.csv.

Downloads hermitdave/FrequencyWords' es_50k.txt (word-form frequency counts
from OpenSubtitles, MIT licensed), lemmatizes each word-form with the same
spaCy pipeline used at runtime (analyzer/server.py), and aggregates counts
per lemma. Using the same lemmatizer here as at runtime avoids lemma-key
mismatches between the frequency dictionary and live analysis.

Run manually, from the analyzer/ directory with its venv active:

    python scripts/build_frequency_dict.py

Only needs to be re-run if the source corpus or spaCy model version changes.
The output CSV is checked into git; nothing at runtime depends on this
script or on spaCy being available outside this one-off build step.
"""

import csv
import urllib.request
from collections import defaultdict
from pathlib import Path

import spacy

SOURCE_URL = "https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018/es/es_50k.txt"
OUTPUT_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_lemma_freq.csv"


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

    print("Loading es_core_news_md ...")
    nlp = spacy.load("es_core_news_md", disable=["parser", "ner"])

    lemma_totals: dict[str, int] = defaultdict(int)
    words = [w for w, _ in word_counts]
    counts = [c for _, c in word_counts]

    print("Lemmatizing ...")
    for doc, count in zip(nlp.pipe(words, batch_size=256), counts):
        if len(doc) == 0:
            continue
        lemma = doc[0].lemma_.lower()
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
