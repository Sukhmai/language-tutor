"""One-off offline script: builds data/<lang>_lemma_pseudowords.csv.

Generates plausible-but-nonexistent word forms ("pseudowords") used
as the overclaiming-detection items in the Yes/No vocabulary probe (see
backend/internal/vocab/probe.go, backend/internal/vocab/irt). A user
claiming to know a pseudoword is direct per-item evidence of overclaiming
(random guessing, cognate-driven false positives, etc.) -- this is the
classic Yes/No vocabulary-size test design (Meara's X_Lex/Yes-No tests),
and it needs no explicit cognate detection because it catches overclaiming
generally.

For a pseudoword to be a meaningful "catch" item, it has to look like it
could be a real word at the frequency band it's standing in for -- an
obviously-fake string is trivially rejected and tests nothing. So this
script:

  1. Reads data/es_probe_lexemes.csv (the dictionary-validated, non-name
     probe population built by build_probe_lexicon.py) and splits its dense
     ranks into NUM_BANDS. Log-spaced bands match the log(rank) difficulty
     model used everywhere in internal/vocab/irt.
  2. For each band, trains an order-3 character-level Markov model on the
     real lemmas in that band (falling back to the whole list if a band is
     too small to fit a model), and samples candidate forms with lengths
     drawn from that band's real-lemma length distribution.
  3. Rejects any candidate that collides with a real lemma anywhere in the
     full frequency list (case-insensitive), not just the eligible pool --
     guarantees genuine non-words regardless of which band produced it.
  4. Also rejects any candidate that happens to be a common word of the
     learner's *other* language (FOREIGN_WORD_LISTS: hermitdave/
     FrequencyWords' en_50k.txt for Spanish/French/German/Italian,
     es_50k.txt for English; same
     MIT-licensed source family as build_frequency_dict.py). The training
     corpus is Spanish-language movie/TV subtitles, which are full of English
     proper nouns and loanwords, so the character model can and does
     occasionally reproduce a real English word (spot-checked: "her",
     "north", "comet" all showed up in an early run) -- a bad "catch" item
     for a bilingual test-taker, who could plausibly claim to know it for
     the wrong reason and quietly corrupt the false-alarm signal the whole
     probe relies on.
  5. Assigns each surviving pseudoword difficulty = log(midpoint rank of
     its band), so real words and pseudowords share one difficulty axis at
     fit time.

No third-party dependencies (random, csv, math, collections, urllib) -- so
unlike build_frequency_dict.py this can run in a bare local venv, though it
does need network access to fetch the English exclusion list:

    python scripts/build_pseudoword_dict.py

Pass --language (and --artifact-dir if the artifacts are not in data/) for
another language; it reads <lang>_lemma_freq.csv and <lang>_probe_lexemes.csv.

Only needs to be re-run if the frequency or probe-lexicon artifact changes,
or the generation parameters below change. The output CSV is checked into
git; nothing at runtime depends on this script.
"""

import argparse
import csv
import math
import random
import urllib.request
from collections import defaultdict
from pathlib import Path

DEFAULT_ARTIFACT_DIR = Path(__file__).resolve().parent.parent.parent / "data"

FREQUENCY_WORDS_URL = "https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018/{lang}/{lang}_50k.txt"
# Language whose common words a pseudoword must not accidentally spell.
FOREIGN_WORD_LISTS = {"es": "en", "en": "es", "fr": "en", "de": "en", "it": "en"}

NUM_BANDS = 10
PSEUDOWORDS_PER_BAND = 60
MAX_RANK = 20000  # matches probeMaxRank in internal/vocab/probe.go
NGRAM_ORDER = 3
MIN_LEN, MAX_LEN = 3, 14
RNG_SEED = 42

START = "\0"  # sentinel for "start of word" in the n-gram model


def load_ranked_probe_lemmas(probe_lexicon_csv_path: Path) -> list[str]:
    with probe_lexicon_csv_path.open(newline="", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        required = {"lemma", "rank"}
        if not required.issubset(reader.fieldnames or set()):
            raise ValueError(f"{probe_lexicon_csv_path} must contain {sorted(required)}")
        rows = [(row["lemma"], int(row["rank"])) for row in reader if row.get("lemma")]
    rows.sort(key=lambda row: row[1])
    for expected_rank, (_, rank) in enumerate(rows, start=1):
        if rank != expected_rank:
            raise ValueError(f"{probe_lexicon_csv_path} has non-contiguous rank {rank}, want {expected_rank}")
    return [lemma for lemma, _ in rows[:MAX_RANK]]


def load_all_frequency_lemmas(freq_csv_path: Path) -> set[str]:
    with freq_csv_path.open(newline="", encoding="utf-8") as f:
        reader = csv.DictReader(f)
        if "lemma" not in (reader.fieldnames or []):
            raise ValueError(f"{freq_csv_path} must contain a lemma column")
        return {row["lemma"].lower() for row in reader if row.get("lemma")}


def load_foreign_words(foreign_language: str) -> set[str]:
    """Word-form column of hermitdave/FrequencyWords' <lang>_50k.txt,
    lowercased -- used only to reject generated pseudowords that happen to be
    real words of the learner's other language (see module docstring point
    4), not as a primary data source."""
    url = FREQUENCY_WORDS_URL.format(lang=foreign_language)
    print(f"Downloading {url} ...")
    with urllib.request.urlopen(url) as resp:
        lines = resp.read().decode("utf-8").splitlines()
    words = set()
    for line in lines:
        parts = line.strip().split()
        if parts:
            words.add(parts[0].lower())
    return words


def band_edges(n: int, num_bands: int) -> list[tuple[int, int]]:
    """Log-spaced [start, end) rank index pairs covering [0, n)."""
    log_n = math.log(n)
    edges = [0] + [round(math.exp(log_n * (i + 1) / num_bands)) for i in range(num_bands)]
    edges[-1] = n
    return [(edges[i], max(edges[i], edges[i + 1])) for i in range(num_bands)]


def train_ngram_model(words: list[str]) -> dict[str, list[str]]:
    """Maps an (order-1)-char context to the list of chars observed to
    follow it, across all training words. Sampling draws uniformly from
    this list rather than tracking counts -- good enough for generating
    plausible-looking strings, and keeps this dependency-free."""
    model: dict[str, list[str]] = defaultdict(list)
    for word in words:
        padded = START * (NGRAM_ORDER - 1) + word + "$"
        for i in range(len(padded) - NGRAM_ORDER + 1):
            context = padded[i : i + NGRAM_ORDER - 1]
            nxt = padded[i + NGRAM_ORDER - 1]
            model[context].append(nxt)
    return model


def sample_word(model: dict[str, list[str]], length: int, rng: random.Random) -> str | None:
    context = START * (NGRAM_ORDER - 1)
    out = []
    for _ in range(length * 3):  # generous attempt budget before giving up
        choices = model.get(context)
        if not choices:
            return None
        nxt = rng.choice(choices)
        if nxt == "$":
            if len(out) >= MIN_LEN:
                return "".join(out)
            context = START * (NGRAM_ORDER - 1)
            out = []
            continue
        out.append(nxt)
        if len(out) >= length:
            return "".join(out)
        context = (context + nxt)[-(NGRAM_ORDER - 1) :]
    return None


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("--language", default="es", choices=sorted(FOREIGN_WORD_LISTS))
    parser.add_argument("--artifact-dir", type=Path, default=DEFAULT_ARTIFACT_DIR)
    args = parser.parse_args()
    freq_csv_path = args.artifact_dir / f"{args.language}_lemma_freq.csv"
    probe_csv_path = args.artifact_dir / f"{args.language}_probe_lexemes.csv"
    output_path = args.artifact_dir / f"{args.language}_lemma_pseudowords.csv"

    lemmas = load_ranked_probe_lemmas(probe_csv_path)
    if not lemmas:
        raise ValueError("probe lexicon is empty")
    print(f"Loaded {len(lemmas)} ranked probe lexemes (capped at {MAX_RANK})")

    real_lemma_set = load_all_frequency_lemmas(freq_csv_path)
    foreign_word_set = load_foreign_words(FOREIGN_WORD_LISTS[args.language])
    print(f"Loaded {len(foreign_word_set)} {FOREIGN_WORD_LISTS[args.language]} words to exclude")
    rng = random.Random(RNG_SEED)

    rows: list[tuple[str, float]] = []
    seen_forms: set[str] = set()

    for band_idx, (start, end) in enumerate(band_edges(len(lemmas), NUM_BANDS)):
        band_words = lemmas[start:end]
        if len(band_words) < 20:
            # Band too small to fit its own model -- fall back to the whole
            # list rather than skip the band, so every band still gets
            # pseudowords for sampling/fitting to draw on.
            band_words = lemmas

        midpoint_rank = (start + end) / 2 + 1  # +1: ranks are 1-indexed
        difficulty = math.log(midpoint_rank)

        produced = 0
        # A band of a few very short, very common words (English ranks
        # 16-38: "the", "and", ...) yields a model that mostly reproduces
        # real words, all rejected below. Retry on the whole list if the
        # band's own model underproduces. Bands that already fill their
        # quota never reach the retry, so existing outputs are unchanged.
        for training_words in (band_words, lemmas):
            model = train_ngram_model(training_words)
            lengths = [len(w) for w in training_words if MIN_LEN <= len(w) <= MAX_LEN] or [6]
            attempts = 0
            while produced < PSEUDOWORDS_PER_BAND and attempts < PSEUDOWORDS_PER_BAND * 50:
                attempts += 1
                length = rng.choice(lengths)
                candidate = sample_word(model, length, rng)
                if candidate is None:
                    continue
                if candidate in real_lemma_set or candidate in foreign_word_set or candidate in seen_forms:
                    continue
                seen_forms.add(candidate)
                rows.append((candidate, difficulty))
                produced += 1
            if produced >= PSEUDOWORDS_PER_BAND or training_words is lemmas:
                break

        print(f"Band {band_idx} (ranks {start + 1}-{end}): generated {produced} pseudowords, difficulty={difficulty:.3f}")

    output_path.parent.mkdir(parents=True, exist_ok=True)
    with output_path.open("w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["form", "difficulty"])
        for form, difficulty in rows:
            writer.writerow([form, difficulty])

    print(f"Wrote {len(rows)} pseudowords to {output_path}")


if __name__ == "__main__":
    main()
