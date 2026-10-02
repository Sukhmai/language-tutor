"""Print common lemmas with their primary dictionary gloss for manual review.

Usage: python3 scripts/review_reference.py en es tmp/reference 100
"""

import csv
from pathlib import Path
import sys


def main() -> None:
    if len(sys.argv) not in (4, 5):
        raise SystemExit("usage: python3 scripts/review_reference.py <source> <target> <artifact-dir> [top-n]")
    source, target, directory = sys.argv[1:4]
    directory = Path(directory)
    top = int(sys.argv[4]) if len(sys.argv) == 5 else 100
    sense_name = "es_lemma_senses.csv" if (source, target) == ("es", "en") else f"{source}_{target}_lemma_senses.csv"
    primary = {}
    with (directory / sense_name).open(newline="", encoding="utf-8") as file:
        for row in csv.DictReader(file):
            if row["is_primary_lemma"] == "1" and row["sense_rank"] == "1":
                primary[row["lemma"]] = (row["pos"], row["translation"])
    print("rank\tlemma\tpos\tprimary_gloss")
    with (directory / f"{source}_lemma_freq.csv").open(newline="", encoding="utf-8") as file:
        for rank, row in enumerate(csv.DictReader(file), 1):
            if rank > top:
                break
            pos, gloss = primary.get(row["lemma"], ("", "<missing>"))
            print(f"{rank}\t{row['lemma']}\t{pos}\t{gloss}")


if __name__ == "__main__":
    main()
