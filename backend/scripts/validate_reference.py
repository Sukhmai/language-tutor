"""Validate reference CSV relationships before a database refresh.

Usage: python3 scripts/validate_reference.py en es tmp/reference
"""

from collections import defaultdict
import csv
import math
from pathlib import Path
import sys

PROBE_BANDS = 10  # must equal probeNumBands in internal/vocab/probe.go
MIN_PSEUDOWORDS_PER_BAND = 30


def read_rows(path: Path, header: list[str]) -> list[dict[str, str]]:
    with path.open(newline="", encoding="utf-8") as file:
        reader = csv.DictReader(file)
        if reader.fieldnames != header:
            raise ValueError(f"{path}: header {reader.fieldnames!r}, want {header!r}")
        rows = list(reader)
    if not rows:
        raise ValueError(f"{path}: no data rows")
    return rows


def validate(source: str, target: str, directory: Path) -> dict[str, float | int]:
    frequency = read_rows(directory / f"{source}_lemma_freq.csv", ["lemma", "frequency"])
    lexeme = read_rows(directory / f"{source}_lexeme_freq.csv", ["lemma", "pos", "pos_share"])
    senses_name = "es_lemma_senses.csv" if (source, target) == ("es", "en") else f"{source}_{target}_lemma_senses.csv"
    senses = read_rows(directory / senses_name,
                      ["lemma", "pos", "sense_rank", "translation", "is_primary_lemma"])

    lemmas = set()
    previous = math.inf
    for row in frequency:
        lemma = row["lemma"]
        value = float(row["frequency"])
        if not lemma or lemma in lemmas or not math.isfinite(value) or value <= 0 or value > previous:
            raise ValueError(f"invalid or unsorted frequency for {lemma!r}")
        lemmas.add(lemma)
        previous = value

    shares: dict[str, float] = defaultdict(float)
    lexeme_keys = set()
    skipped_lexemes = 0
    for row in lexeme:
        key = (row["lemma"], row["pos"])
        value = float(row["pos_share"])
        if key in lexeme_keys or not 0 <= value <= 1:
            raise ValueError(f"invalid POS share for {key!r}")
        lexeme_keys.add(key)
        if key[0] not in lemmas:
            skipped_lexemes += 1
            continue
        shares[key[0]] += value
    for lemma, total in shares.items():
        if abs(total - 1) > 0.0001:
            raise ValueError(f"POS shares sum to {total:.6f} for {lemma!r}")

    ranks: dict[tuple[str, str], set[int]] = defaultdict(set)
    primary: dict[str, int] = defaultdict(int)
    sense_lemmas = set()
    for row in senses:
        key = (row["lemma"], row["pos"])
        rank = int(row["sense_rank"])
        is_primary = int(row["is_primary_lemma"])
        if key[0] not in lemmas or not key[1] or not row["translation"].strip():
            raise ValueError(f"invalid sense for {key!r}")
        if rank < 1 or rank in ranks[key] or is_primary not in (0, 1):
            raise ValueError(f"invalid or duplicate sense rank for {key!r}")
        if is_primary and rank != 1:
            raise ValueError(f"non-primary rank flagged for {key!r}")
        ranks[key].add(rank)
        primary[key[0]] += is_primary
        sense_lemmas.add(key[0])
    for key, values in ranks.items():
        if values != set(range(1, len(values) + 1)):
            raise ValueError(f"non-contiguous sense ranks for {key!r}")
    for lemma, count in primary.items():
        if count != 1:
            raise ValueError(f"expected one primary sense for {lemma!r}, got {count}")

    top100 = sum(row["lemma"] in sense_lemmas for row in frequency[:100])
    top1000 = sum(row["lemma"] in sense_lemmas for row in frequency[:1000])
    return {"frequency_lemmas": len(frequency), "lexeme_rows": len(lexeme),
            "lexeme_rows_without_frequency": skipped_lexemes,
            "sense_rows": len(senses), "sense_lemmas": len(sense_lemmas),
            "top100_sense_coverage": top100 / min(100, len(frequency)),
            "top1000_sense_coverage": top1000 / min(1000, len(frequency))}


def validate_probe(source: str, directory: Path) -> dict[str, float | int]:
    """Checks the Yes/No probe artifacts (analyzer/scripts/build_probe_lexicon.py
    and build_pseudoword_dict.py) against the frequency lemmas."""
    lemmas = {row["lemma"].lower() for row in read_rows(directory / f"{source}_lemma_freq.csv", ["lemma", "frequency"])}
    lexicon = read_rows(directory / f"{source}_probe_lexemes.csv", ["lemma", "rank"])
    for expected, row in enumerate(lexicon, start=1):
        if int(row["rank"]) != expected:
            raise ValueError(f"probe rank {row['rank']} for {row['lemma']!r}, want dense rank {expected}")
        if row["lemma"].lower() not in lemmas:
            raise ValueError(f"probe lexeme {row['lemma']!r} is not a frequency lemma")

    pseudowords = read_rows(directory / f"{source}_lemma_pseudowords.csv", ["form", "difficulty"])
    forms = set()
    per_band: dict[float, int] = defaultdict(int)
    for row in pseudowords:
        form = row["form"]
        if not form or form in forms or form.lower() in lemmas:
            raise ValueError(f"pseudoword {form!r} is empty, duplicated, or a real lemma")
        forms.add(form)
        per_band[float(row["difficulty"])] += 1
    if len(per_band) != PROBE_BANDS:
        raise ValueError(f"pseudowords cover {len(per_band)} difficulty bands, want {PROBE_BANDS}")
    starved = [d for d, n in per_band.items() if n < MIN_PSEUDOWORDS_PER_BAND]
    if starved:
        raise ValueError(f"bands with fewer than {MIN_PSEUDOWORDS_PER_BAND} pseudowords: {sorted(starved)}")
    return {"probe_lexemes": len(lexicon), "pseudowords": len(pseudowords)}


def main() -> None:
    if len(sys.argv) != 4:
        raise SystemExit("usage: python3 scripts/validate_reference.py <source> <target> <artifact-dir>")
    report = validate(sys.argv[1], sys.argv[2], Path(sys.argv[3]))
    for key, value in report.items():
        print(f"{key}: {value}")
    directory = Path(sys.argv[3])
    if (directory / f"{sys.argv[1]}_probe_lexemes.csv").exists():
        for key, value in validate_probe(sys.argv[1], directory).items():
            print(f"{key}: {value}")


if __name__ == "__main__":
    main()
