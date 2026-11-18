"""Build English reference CSVs for an English -> Spanish course.

Run in the analyzer image, which pins the same spaCy model as live analysis:

    docker run --rm -v "$PWD/..:/repo" -w /repo/backend \
      language-tutor-analyzer python -u scripts/build_english_reference.py

The source URLs and sample stride are recorded in a manifest beside the CSVs.
The Kaikki input is the *Spanish* Wiktionary edition: English headwords have
Spanish glosses there. The English edition's English definitions are not
Spanish translations.
"""

from __future__ import annotations

import argparse
from collections import Counter, defaultdict
import csv
from datetime import datetime, timezone
import gzip
import hashlib
import json
from pathlib import Path
import re
import time
import urllib.request

import spacy

import sys

# Shared with analyzer/scripts (the repo is mounted whole when these run in the
# analyzer image).
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "analyzer" / "scripts"))
from sense_pointers import is_pointer_gloss, order_senses, resolve_pointers  # noqa: E402


FREQUENCY_URL = "https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018/en/en_50k.txt"
OPUS_URL = "https://object.pouta.csc.fi/OPUS-OpenSubtitles/v2018/mono/en.txt.gz"
SENSE_URL = "https://kaikki.org/eswiktionary/raw-wiktextract-data.jsonl.gz"
MODEL = "en_core_web_sm"
DATA_DIR = Path(__file__).resolve().parent.parent / "tmp" / "reference"
SKIP_POS = {"PUNCT", "SPACE", "SYM", "X"}
POS_FOLD = {"AUX": "VERB"}
# The source list splits some subtitle contractions into fragments. Counting
# "don"/"t" from "don't" as independent lemmas would put them among the
# most frequent English words, even though the runtime analyzer sees a verb
# plus a negation in context.
CONTRACTION_FRAGMENTS = {"'s", "'t", "n't", "t", "don", "isn", "wasn", "weren", "aren",
                         "doesn", "didn", "wouldn", "shouldn", "couldn",
                         "hasn", "haven", "hadn"}
POS_MAP = {
    "noun": "NOUN", "proper noun": "PROPN", "name": "PROPN",
    "verb": "VERB", "adj": "ADJ", "adv": "ADV", "pron": "PRON",
    "det": "DET", "article": "DET", "num": "NUM", "intj": "INTJ",
    "prep": "ADP", "conj": "CCONJ", "particle": "PART",
}
SKIP_TAGS = {"archaic", "dated", "obsolete", "rare", "historical", "form-of"}
FORM_GLOSS = re.compile(r"^(?:forma|plural|pasado|participio|tercera persona|comparativo|superlativo)\b", re.I)
# High-frequency function words and modals need concise initial glosses.
# Wiktionary often puts a grammatical explanation or a rare lexical sense
# first; the contextual translation pass still resolves ambiguous tokens.
CURATED_FIRST_GLOSS = {
    ("a", "DET"): "un, una",
    ("about", "ADP"): "sobre, acerca de",
    ("an", "DET"): "un, una",
    ("by", "ADP"): "por",
    ("can", "VERB"): "poder",
    ("could", "VERB"): "podría, podía",
    ("it", "PRON"): "eso, ello",
    ("on", "ADP"): "sobre, en",
    ("one", "NUM"): "uno",
    ("the", "DET"): "el, la, los, las",
    ("will", "VERB"): "auxiliar de futuro",
    ("well", "ADV"): "bien",
    ("would", "VERB"): "auxiliar de condicional",
    ("you", "PRON"): "tú, usted, ustedes",
}


def open_source(url: str):
    req = urllib.request.Request(url, headers={"User-Agent": "language-tutor-reference-builder/1.0"})
    return urllib.request.urlopen(req, timeout=120)


def download_source(url: str, path: Path) -> dict:
    """Cache a large gzip source, resuming byte ranges after disconnects."""
    path.parent.mkdir(parents=True, exist_ok=True)
    head = urllib.request.Request(url, method="HEAD", headers={"User-Agent": "language-tutor-reference-builder/1.0"})
    with urllib.request.urlopen(head, timeout=60) as response:
        expected = int(response.headers["Content-Length"])
        etag = response.headers.get("ETag", "")
        modified = response.headers.get("Last-Modified", "")
    metadata_path = path.with_name(path.name + ".meta.json")
    if path.exists():
        metadata = json.loads(metadata_path.read_text()) if metadata_path.exists() else {}
        if metadata and (metadata.get("etag") != etag or metadata.get("content_length") != expected):
            path.unlink()
            metadata_path.unlink()
    if path.exists() and path.stat().st_size > expected:
        path.unlink()
    for attempt in range(20):
        size = path.stat().st_size if path.exists() else 0
        if size == expected:
            break
        headers = {"User-Agent": "language-tutor-reference-builder/1.0"}
        if size:
            headers["Range"] = f"bytes={size}-"
            if etag:
                headers["If-Range"] = etag
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers=headers), timeout=120) as response:
                if size and response.status != 206:
                    print("Source changed or range ignored; restarting download", flush=True)
                    path.unlink()
                    continue
                with path.open("ab" if size else "wb") as output:
                    while chunk := response.read(1024 * 1024):
                        output.write(chunk)
            print(f"Cached {path.stat().st_size:,}/{expected:,} bytes at {path}", flush=True)
        except (OSError, EOFError) as error:
            print(f"Download interrupted at {path.stat().st_size:,} bytes: {error}", flush=True)
            time.sleep(min(2 ** attempt, 30))
    else:
        raise RuntimeError(f"could not finish download of {url} after 20 attempts")
    if path.stat().st_size != expected:
        raise RuntimeError(f"incomplete source cache: {path.stat().st_size} != {expected}")
    metadata = {"url": url, "content_length": expected, "etag": etag, "last_modified": modified}
    metadata_path.write_text(json.dumps(metadata, indent=2) + "\n")
    return metadata


def build_frequencies(nlp, output_dir: Path) -> dict:
    print(f"Downloading {FREQUENCY_URL}", flush=True)
    with open_source(FREQUENCY_URL) as response:
        raw = response.read()
    counts = []
    for line in raw.decode("utf-8").splitlines():
        parts = line.rsplit(" ", 1)
        if len(parts) != 2:
            continue
        try:
            count = int(parts[1])
        except ValueError:
            continue
        counts.append((parts[0], count))
    totals: Counter[str] = Counter()
    for (surface, count), doc in zip(counts, nlp.pipe((word for word, _ in counts), batch_size=256)):
        if surface.lower() in CONTRACTION_FRAGMENTS:
            continue
        words = [token for token in doc if not token.is_space and token.pos_ not in SKIP_POS]
        if len(words) != 1:
            continue
        lemma = words[0].lemma_.lower().strip()
        if lemma and any(char.isalpha() for char in lemma):
            totals[lemma] += count
    output = output_dir / "en_lemma_freq.csv"
    with output.open("w", newline="", encoding="utf-8") as file:
        writer = csv.writer(file)
        writer.writerow(["lemma", "frequency"])
        writer.writerows(sorted(totals.items(), key=lambda item: (-item[1], item[0])))
    print(f"Wrote {len(totals):,} lemmas to {output}", flush=True)
    return {"url": FREQUENCY_URL, "source_sha256": hashlib.sha256(raw).hexdigest(), "rows": len(totals)}


def load_lemmas(output_dir: Path) -> set[str]:
    with (output_dir / "en_lemma_freq.csv").open(newline="", encoding="utf-8") as file:
        return {row["lemma"] for row in csv.DictReader(file)}


def build_pos_shares(nlp, output_dir: Path, sample_stride: int, min_count: int) -> dict:
    target_lemmas = load_lemmas(output_dir)
    counts: dict[str, Counter[str]] = defaultdict(Counter)
    sampled_tokens = 0
    lines_scanned = 0
    next_report = 1_000_000
    source = output_dir / "sources" / "en_opus.txt.gz"
    source_meta = download_source(OPUS_URL, source)
    print(f"Sampling {source}; every {sample_stride}th line", flush=True)
    with gzip.open(source, "rb") as compressed:
        def sampled_lines():
            nonlocal lines_scanned
            for raw in compressed:
                lines_scanned += 1
                if lines_scanned % sample_stride == 0:
                    line = raw.decode("utf-8", errors="replace").strip()
                    if line:
                        yield line

        for doc in nlp.pipe(sampled_lines(), batch_size=256):
            for token in doc:
                if token.is_space or token.pos_ in SKIP_POS:
                    continue
                lemma = token.lemma_.lower().strip()
                if lemma in target_lemmas:
                    counts[lemma][POS_FOLD.get(token.pos_, token.pos_)] += 1
                    sampled_tokens += 1
            if sampled_tokens >= next_report:
                print(f"  tagged {sampled_tokens:,} target tokens", flush=True)
                next_report += 1_000_000
    output = output_dir / "en_lexeme_freq.csv"
    rows = 0
    with output.open("w", newline="", encoding="utf-8") as file:
        writer = csv.writer(file)
        writer.writerow(["lemma", "pos", "pos_share"])
        for lemma in sorted(counts):
            total = sum(counts[lemma].values())
            if total < min_count:
                continue
            for pos, count in sorted(counts[lemma].items()):
                writer.writerow([lemma, pos, f"{count / total:.6f}"])
                rows += 1
    print(f"Wrote {rows:,} POS shares from {sampled_tokens:,} tokens to {output}", flush=True)
    return {**source_meta, "sample_stride": sample_stride, "min_lemma_count": min_count,
            "lines_scanned": lines_scanned, "sampled_tokens": sampled_tokens, "rows": rows}


def load_pos_shares(output_dir: Path) -> dict[str, dict[str, float]]:
    shares: dict[str, dict[str, float]] = defaultdict(dict)
    path = output_dir / "en_lexeme_freq.csv"
    if not path.exists():
        print(f"WARNING: {path} missing; primary POS will be provisional", flush=True)
        return shares
    with path.open(newline="", encoding="utf-8") as file:
        for row in csv.DictReader(file):
            shares[row["lemma"]][row["pos"]] = float(row["pos_share"])
    return shares


def extract_spanish_senses(entry: dict) -> list[str]:
    if entry.get("tags") and "form-of" in entry["tags"]:
        return []
    glosses = []
    seen = set()
    for sense in entry.get("senses", []):
        if SKIP_TAGS.intersection(sense.get("tags", [])) or sense.get("form_of"):
            continue
        candidates = sense.get("glosses") or []
        if not candidates:
            continue
        gloss = re.sub(r"\s+", " ", candidates[-1]).strip()
        if not gloss or FORM_GLOSS.match(gloss) or len(gloss) > 120:
            continue
        normalized = gloss.casefold().rstrip(".;")
        if normalized not in seen:
            seen.add(normalized)
            glosses.append(gloss)
    return glosses


def build_senses(output_dir: Path) -> dict:
    target_lemmas = load_lemmas(output_dir)
    shares = load_pos_shares(output_dir)
    senses: dict[tuple[str, str], list[str]] = defaultdict(list)
    scanned = 0
    matched = 0
    source = output_dir / "sources" / "eswiktionary.jsonl.gz"
    source_meta = download_source(SENSE_URL, source)
    print(f"Reading {source}", flush=True)
    with gzip.open(source, "rb") as compressed:
        for raw in compressed:
            scanned += 1
            try:
                entry = json.loads(raw)
            except json.JSONDecodeError:
                continue
            if entry.get("lang_code") != "en":
                continue
            lemma = str(entry.get("word", "")).lower()
            if lemma not in target_lemmas:
                continue
            pos = POS_MAP.get(entry.get("pos", ""))
            if pos is None:
                continue
            glosses = extract_spanish_senses(entry)
            if not glosses:
                continue
            key = (lemma, pos)
            existing = {gloss.casefold() for gloss in senses[key]}
            for gloss in glosses:
                if gloss.casefold() not in existing:
                    senses[key].append(gloss)
                    existing.add(gloss.casefold())
            matched += 1
            if scanned % 500_000 == 0:
                print(f"  scanned {scanned:,} entries; matched {matched:,}", flush=True)
    by_lemma: dict[str, list[str]] = defaultdict(list)
    for key, gloss in CURATED_FIRST_GLOSS.items():
        if key[0] in target_lemmas and (key in senses or key[1] in shares.get(key[0], {})):
            senses[key] = [gloss] + [existing for existing in senses[key]
                                     if existing.casefold().rstrip(".;") != gloss.casefold()]
    # Same-meaning pointers inherit their target's senses, pointer glosses ("Grafía alternativa de valour.") rank last and never
    # make a POS the primary when another POS has a real rank-1 sense.
    resolve_pointers(senses, "es")
    for key in senses:
        senses[key] = order_senses(senses[key], "es")
    for lemma, pos in senses:
        by_lemma[lemma].append(pos)
    primary = {}
    for lemma, poses in by_lemma.items():
        defined = [pos for pos in poses if not is_pointer_gloss(senses[(lemma, pos)][0], "es")] or poses
        primary[lemma] = min(defined, key=lambda pos: (-shares.get(lemma, {}).get(pos, 0), pos))
    output = output_dir / "en_es_lemma_senses.csv"
    rows = 0
    with output.open("w", newline="", encoding="utf-8") as file:
        writer = csv.writer(file)
        writer.writerow(["lemma", "pos", "sense_rank", "translation", "is_primary_lemma"])
        for (lemma, pos), glosses in sorted(senses.items()):
            for rank, gloss in enumerate(glosses, 1):
                writer.writerow([lemma, pos, rank, gloss, int(rank == 1 and primary[lemma] == pos)])
                rows += 1
    print(f"Wrote {rows:,} Spanish senses over {len(by_lemma):,} English lemmas to {output}", flush=True)
    return {**source_meta, "entries_scanned": scanned, "entries_matched": matched,
            "lemmas": len(by_lemma), "rows": rows, "primary_pos_from_corpus": bool(shares)}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", type=Path, default=DATA_DIR)
    parser.add_argument("--stage", choices=["all", "frequency", "pos", "senses"], default="all")
    parser.add_argument("--sample-stride", type=int, default=128)
    parser.add_argument("--min-pos-count", type=int, default=20)
    args = parser.parse_args()
    if args.sample_stride < 1 or args.min_pos_count < 1:
        parser.error("sample stride and minimum POS count must be positive")
    args.output_dir.mkdir(parents=True, exist_ok=True)
    manifest_path = args.output_dir / "en_es_reference_manifest.json"
    manifest = json.loads(manifest_path.read_text()) if manifest_path.exists() else {}
    manifest.update({"source_language": "en", "target_language": "es", "model": MODEL,
                     "built_at": datetime.now(timezone.utc).isoformat()})
    nlp = spacy.load(MODEL, disable=["parser", "ner"]) if args.stage != "senses" else None
    if nlp is not None:
        manifest["model_version"] = nlp.meta.get("version")
        manifest["spacy_version"] = spacy.__version__
    if args.stage in ("all", "frequency"):
        manifest["frequency"] = build_frequencies(nlp, args.output_dir)
    if args.stage in ("all", "pos"):
        manifest["pos"] = build_pos_shares(nlp, args.output_dir, args.sample_stride, args.min_pos_count)
    if args.stage in ("all", "senses"):
        manifest["senses"] = build_senses(args.output_dir)
    artifacts = {}
    for filename in ("en_lemma_freq.csv", "en_lexeme_freq.csv", "en_es_lemma_senses.csv"):
        path = args.output_dir / filename
        if path.exists():
            artifacts[filename] = hashlib.sha256(path.read_bytes()).hexdigest()
    manifest["artifact_sha256"] = artifacts
    manifest_path.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n")
    print(f"Wrote {manifest_path}", flush=True)


if __name__ == "__main__":
    main()
