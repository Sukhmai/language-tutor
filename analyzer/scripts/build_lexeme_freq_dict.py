"""One-off offline script: builds data/es_lexeme_freq.csv.

Produces the per-POS *distribution* of every lemma -- what share of a
lemma's occurrences are DET vs PRON, ADP vs NOUN, and so on. This is the
data the rest of the system was missing: lemma_frequencies is keyed
(language, lemma) with no pos, and build_frequency_dict.py tags isolated
word-forms (one form per doc), which is a context-free POS guess and cannot
yield a distribution at all.

Deliberately writes shares, never counts. lemma_frequencies descends from
hermitdave's es_50k.txt, whose counts were computed over the *entire*
OpenSubtitles corpus; the sample taken here is a single-digit percentage of
it, so its absolute tail counts would be strictly worse than what already
exists. Shares converge far faster than absolute counts, so the split is:
magnitude from the existing full-corpus data, per-POS split from this
sample. Absolute lexeme frequency is the product, computed at load time.

Two alignment rules keep this consistent with the runtime pipeline
(analyzer/server.py), because a lemma key that disagrees with
lemma_frequencies or lexemes is worse than no data:

  * Lemmas and POS tags are corrected with
    lemma_correction.correct_annotations, exactly as server.py does.
    Correction runs over distinct (surface, spacy_lemma, pos) types rather
    than per occurrence, collapsing ~100M lt-proc inputs down to a few
    hundred thousand.
  * AUX counts are folded into VERB, mirroring the deliberate collapse in
    senseIndex.lookup (backend/internal/text/handlers.go). Wiktionary has no
    AUX category, so build_sense_dict.py's POS_MAP never emits one and an
    AUX-tagged token would otherwise have no lexeme to attach to.

Must be run where both spaCy's es_core_news_md and Apertium's lt-proc/
apertium-eng-spa are installed -- i.e. inside the analyzer image, not a
bare local venv. From the repo root, after `docker compose build analyzer`:

    docker run --rm -v "$(pwd):/repo" -w /repo/analyzer \\
        language-tutor-analyzer python -u scripts/build_lexeme_freq_dict.py

Time a small slice first (--target-tokens 1000000) and scale from there.
Only needs to be re-run if the source corpus, spaCy model, or Apertium
dictionary version changes. The output CSV is checked into git; nothing at
runtime depends on this script.

Corpus: OPUS OpenSubtitles v2018 Spanish monolingual. Per OPUS's terms,
please credit http://www.opensubtitles.org/ in anything published from it.
"""

import argparse
import csv
import gzip
import hashlib
import os
import sys
import urllib.request
from collections import Counter, defaultdict
from pathlib import Path

import spacy

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
from lemma_correction import correct_annotations  # noqa: E402
from spelling_variants import load_variants, normalize_text  # noqa: E402

SOURCE_URL = "https://object.pouta.csc.fi/OPUS-OpenSubtitles/v2018/mono/es.txt.gz"
DATA_DIR = Path(__file__).resolve().parent.parent.parent / "data"
FREQ_CSV_PATH = DATA_DIR / "es_lemma_freq.csv"
SENSES_CSV_PATH = DATA_DIR / "es_lemma_senses.csv"
OUTPUT_PATH = DATA_DIR / "es_lexeme_freq.csv"
VARIANT_PATH = DATA_DIR / "es_spelling_variants.csv"

# Tags that carry no lexical content and are never dictionary headwords.
# Mirrors needsTranslation in backend/internal/text/handlers.go and the
# translator's skip list in text/translator_client.go.
SKIP_POS = {"PUNCT", "SPACE", "SYM", "X"}

# See module docstring: Wiktionary has no AUX category, so the dictionary
# only ever holds these lemmas under VERB.
POS_FOLD = {"AUX": "VERB"}

# Below this many sampled occurrences a lemma's split is noise dressed up as
# a distribution, so it is omitted entirely and consumers fall back to
# lexemes.is_primary_lemma.
MIN_LEMMA_COUNT = 20

# A pos this far below its lemma's total is reported as a dictionary gap
# only if it is *also* absent from es_lemma_senses.csv -- see the coverage
# report at the end of main().
COVERAGE_REPORT_MIN_SHARE = 0.05


def load_target_lemmas() -> set[str]:
    """The lemma universe lexeme_frequencies is allowed to describe. It FKs
    to lemma_frequencies, so anything outside this set has nowhere to
    attach and no magnitude to be multiplied by."""
    with FREQ_CSV_PATH.open(newline="", encoding="utf-8") as f:
        reader = csv.reader(f)
        next(reader)  # header
        return {row[0] for row in reader if row}


def load_known_lexemes() -> set[tuple[str, str]]:
    """(lemma, pos) pairs the sense dictionary already covers, used only for
    the coverage report."""
    if not SENSES_CSV_PATH.exists():
        return set()
    with SENSES_CSV_PATH.open(newline="", encoding="utf-8") as f:
        return {(r["lemma"], r["pos"]) for r in csv.DictReader(f)}


def stream_lines(stride: int, stop: list[bool], variants: dict[str, str]):
    """Yields every `stride`-th line of the corpus. Striding rather than
    truncating matters: the mono file is grouped by film, so the head of it
    is a few thousand titles, not a sample of Spanish.

    `stop` is the consumer's budget flag. Ending the input rather than
    breaking out of nlp.pipe matters under n_process > 1, where abandoning
    the pipe mid-stream leaves worker processes to be torn down."""
    print(f"Streaming {SOURCE_URL} (stride={stride}) ...")
    with urllib.request.urlopen(SOURCE_URL) as resp, gzip.GzipFile(fileobj=resp) as gz:
        for i, raw in enumerate(gz):
            if stop[0]:
                return
            if i % stride:
                continue
            line = raw.decode("utf-8", errors="replace").strip()
            if line:
                yield normalize_text(line, variants)


def tag(nlp, lines, target_tokens: int, stop: list[bool], processes: int) -> tuple[Counter, int, bool]:
    """Tags until the token budget is met. Returns the (surface, lemma, pos)
    type counter, the token total, and whether the budget was reached before
    the corpus ran out."""
    types: Counter = Counter()
    total = 0
    budget_hit = False
    next_report = 5_000_000
    for doc in nlp.pipe(lines, batch_size=256, n_process=processes):
        for tok in doc:
            if tok.is_space or tok.pos_ in SKIP_POS:
                continue
            lemma = tok.lemma_.lower()
            if not lemma:
                continue
            types[(tok.text.lower(), lemma, tok.pos_)] += 1
            total += 1
        if total >= target_tokens:
            budget_hit = True
            stop[0] = True
        if total >= next_report:
            # flush: a long run is usually redirected to a file, where
            # Python's block buffering would otherwise hide progress until
            # the process exits.
            print(f"  ...{total:,} tokens tagged, {len(types):,} distinct types", flush=True)
            next_report += 5_000_000
    return types, total, budget_hit


def variant_fingerprint(variants: dict[str, str]) -> str:
    """Stable cache key for the normalization rules used before tagging."""
    content = "\n".join(f"{variant}\0{canonical}" for variant, canonical in sorted(variants.items()))
    return hashlib.sha256(content.encode("utf-8")).hexdigest()


def save_raw_types(path: Path, types: Counter, total: int, variants: dict[str, str]) -> None:
    """Checkpoints the tagging stage. Tagging is ~an hour; everything after
    it is seconds. Without this, a failure in a later stage throws the whole
    run away -- which is exactly what an unescaped Apertium metacharacter
    once did."""
    with path.open("w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["surface", "spacy_lemma", "pos", "count"])
        writer.writerow(["", "", "__total__", total])
        writer.writerow(["", "", "__variant_map__", variant_fingerprint(variants)])
        for (surface, lemma, pos), count in types.items():
            writer.writerow([surface, lemma, pos, count])
    print(f"Checkpointed {len(types):,} types to {path}")


def load_raw_types(path: Path, variants: dict[str, str]) -> tuple[Counter, int]:
    types: Counter = Counter()
    total = 0
    cached_fingerprint = ""
    with path.open(newline="", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            if row["pos"] == "__total__":
                total = int(row["count"])
                continue
            if row["pos"] == "__variant_map__":
                cached_fingerprint = row["count"]
                continue
            types[(row["surface"], row["spacy_lemma"], row["pos"])] = int(row["count"])
    if cached_fingerprint != variant_fingerprint(variants):
        raise ValueError(
            f"{path} was tagged with a different spelling-variant map; delete it or use a new cache path"
        )
    print(f"Resumed {len(types):,} types ({total:,} tokens) from {path}")
    return types, total


def resolve_lemmas(types: Counter) -> dict[tuple[str, str, str], tuple[str, str]]:
    """Applies lemma_correction over distinct types -- one batched lt-proc
    call, not one per occurrence. Returns corrected (lemma, POS) pairs."""
    keys = list(types)
    print(f"Resolving {len(keys):,} distinct types via Apertium readings ...")
    corrected_lemmas, corrected_pos = correct_annotations(
        [key[0] for key in keys],
        [key[2] for key in keys],
        [key[1] for key in keys],
    )
    return {
        key: (corrected_lemmas[i].lower(), corrected_pos[i])
        for i, key in enumerate(keys)
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target-tokens", type=int, default=100_000_000)
    parser.add_argument(
        "--raw-cache", type=Path, default=None,
        help="checkpoint file for the tagged type counts; written after tagging "
             "and reused instead of re-tagging if it already exists",
    )
    parser.add_argument(
        "--processes", type=int, default=max(1, (os.cpu_count() or 2) - 1),
        help="spaCy worker processes; tagging dominates the runtime",
    )
    parser.add_argument(
        "--stride", type=int, default=12,
        help="keep every Nth line; the default pairs with the default budget to "
             "span roughly the whole corpus",
    )
    args = parser.parse_args()

    target_lemmas = load_target_lemmas()
    print(f"Loaded {len(target_lemmas):,} target lemmas from {FREQ_CSV_PATH}")
    variants = load_variants(VARIANT_PATH)
    print(f"Normalizing {len(variants)} dictionary-backed spelling variants")

    if args.raw_cache and args.raw_cache.exists():
        types, total = load_raw_types(args.raw_cache, variants)
    else:
        print("Loading es_core_news_md ...")
        nlp = spacy.load("es_core_news_md", disable=["parser", "ner"])

        print(f"Tagging with {args.processes} process(es) ...")
        stop = [False]
        types, total, budget_hit = tag(
            nlp, stream_lines(args.stride, stop, variants), args.target_tokens, stop, args.processes
        )
        print(f"Tagged {total:,} tokens into {len(types):,} distinct (surface, lemma, pos) types")
        if not budget_hit:
            print(f"WARNING: corpus exhausted at {total:,} tokens, below the "
                  f"{args.target_tokens:,} budget -- lower --stride for a larger sample")
        if args.raw_cache:
            save_raw_types(args.raw_cache, types, total, variants)

    resolved = resolve_lemmas(types)

    lexeme_counts: dict[str, Counter] = defaultdict(Counter)
    for key, count in types.items():
        lemma, corrected_pos = resolved[key]
        if lemma not in target_lemmas:
            continue
        pos = POS_FOLD.get(corrected_pos, corrected_pos)
        lexeme_counts[lemma][pos] += count

    print(f"Aggregated into {len(lexeme_counts):,} lemmas")

    thin = [lemma for lemma, counts in lexeme_counts.items() if sum(counts.values()) < MIN_LEMMA_COUNT]
    for lemma in thin:
        del lexeme_counts[lemma]
    print(f"Dropped {len(thin):,} lemmas below {MIN_LEMMA_COUNT} sampled occurrences")

    DATA_DIR.mkdir(parents=True, exist_ok=True)
    rows = 0
    with OUTPUT_PATH.open("w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["lemma", "pos", "pos_share"])
        for lemma in sorted(lexeme_counts):
            counts = lexeme_counts[lemma]
            lemma_total = sum(counts.values())
            for pos in sorted(counts):
                writer.writerow([lemma, pos, f"{counts[pos] / lemma_total:.6f}"])
                rows += 1

    print(f"Wrote {rows:,} lexeme rows to {OUTPUT_PATH}")

    known = load_known_lexemes()
    if not known:
        return
    gaps = []
    for lemma, counts in lexeme_counts.items():
        lemma_total = sum(counts.values())
        for pos, count in counts.items():
            share = count / lemma_total
            if share >= COVERAGE_REPORT_MIN_SHARE and (lemma, pos) not in known:
                gaps.append((share * lemma_total, share, lemma, pos))
    gaps.sort(reverse=True)
    print(
        f"\nDICTIONARY COVERAGE GAPS: {len(gaps):,} (lemma, pos) pairs hold "
        f">={COVERAGE_REPORT_MIN_SHARE:.0%} of their lemma but have no row in "
        f"{SENSES_CSV_PATH.name}.\nTokens tagged with these get no lexeme_sense_id, "
        "cost an LLM translation call, and cannot be saved.",
        file=sys.stderr,
    )
    by_pos = Counter(pos for _, _, _, pos in gaps)
    for pos, n in by_pos.most_common():
        print(f"  {pos:6s} {n:6,d} lemmas", file=sys.stderr)
    print("  worst by sampled volume:", file=sys.stderr)
    for count, share, lemma, pos in gaps[:25]:
        print(f"    {lemma:20s} {pos:6s} share={share:.2f} n={int(count):,}", file=sys.stderr)


if __name__ == "__main__":
    main()
