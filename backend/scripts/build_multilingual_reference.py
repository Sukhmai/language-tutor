"""Build offline reference CSVs for French, German, and Italian ↔ English.

Run with the analyzer's Python environment, which has the same spaCy models
as the runtime. Stages can be resumed independently:

  python scripts/build_multilingual_reference.py --stage frequency
  python scripts/build_multilingual_reference.py --stage pos
  python scripts/build_multilingual_reference.py --stage senses

The sense stage reads English Wiktionary once for fr/de/it → en and each
target-language Wiktionary for en → fr/de/it. English frequency/POS artifacts
are reused from the existing English reference build.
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

import spacy

import sys

# Shared with analyzer/scripts (the repo is mounted whole when these run in the
# analyzer image).
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "analyzer" / "scripts"))
from sense_pointers import is_pointer_gloss, order_senses, resolve_pointers  # noqa: E402

from build_english_reference import download_source, POS_MAP, POS_FOLD, SKIP_POS, SKIP_TAGS


ROOT = Path(__file__).resolve().parent.parent
DEFAULT_OUTPUT = ROOT / "tmp" / "reference"
LANGUAGES = ("fr", "de", "it")
MODELS = {"en": "en_core_web_sm", "fr": "fr_core_news_sm", "de": "de_core_news_sm", "it": "it_core_news_sm"}
# FrequencyWords separates these French apostrophe fragments from the words
# they attach to. As isolated forms they acquire spurious high lemma ranks.
CONTRACTION_FRAGMENTS = {"fr": {"c", "j", "l", "d", "n", "m", "t", "s", "qu"}}
WIKTIONARY = {
    "en": "https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz",
    "fr": "https://kaikki.org/frwiktionary/raw-wiktextract-data.jsonl.gz",
    "de": "https://kaikki.org/dewiktionary/raw-wiktextract-data.jsonl.gz",
    "it": "https://kaikki.org/itwiktionary/raw-wiktextract-data.jsonl.gz",
}
FORM_GLOSS = {
    "en": re.compile(r"^(?:plural|past tense|past participle|present participle|inflection|form) of\b", re.I),
    "fr": re.compile(r"^(?:forme|pluriel|féminin|participe|flexion) de\b", re.I),
    "de": re.compile(r"^(?:Flexionsform|Plural|Partizip|Konjugation) (?:von|des)\b", re.I),
    "it": re.compile(r"^(?:forma|plurale|femminile|participio|flessione) di\b", re.I),
}
# Wiktionary's first sense is not a usage-frequency ranking. These common
# English words otherwise select obscure senses or a misleading part of speech.
# Each value is (POS, first gloss); the original dictionary senses follow it.
CURATED_ENGLISH_GLOSSES = {
    "fr": {
        "he": ("PRON", "il"), "will": ("VERB", "marque du futur"),
        "would": ("VERB", "marque du conditionnel"),
        "not": ("ADV", "(ne) ... pas"), "no": ("ADV", "non"),
        "if": ("CCONJ", "si"), "well": ("ADV", "bien"),
        "all": ("ADJ", "tout, tous, toute, toutes"),
        "there": ("ADV", "là"), "one": ("NUM", "un, une"),
        "as": ("CCONJ", "comme, alors que"),
        "my": ("ADJ", "mon, ma, mes"), "right": ("ADJ", "correct, juste"),
        "yes": ("INTJ", "oui"), "can": ("VERB", "pouvoir"),
        "could": ("VERB", "pourrait"), "to": ("ADP", "à, vers"),
    },
    "de": {
        "the": ("DET", "der, die, das"), "in": ("ADP", "in"),
        "that": ("PRON", "das, jenes"), "this": ("PRON", "dieses"),
        "do": ("VERB", "tun, machen"), "how": ("ADV", "wie"),
        "will": ("VERB", "werden (Futur)"), "would": ("VERB", "würde"),
        "not": ("ADV", "nicht"), "no": ("ADV", "nein"),
        "if": ("CCONJ", "wenn, falls"), "all": ("ADJ", "alle"),
        "right": ("ADJ", "richtig"), "so": ("ADV", "so"),
        "can": ("VERB", "können"), "could": ("VERB", "könnte"),
        "as": ("CCONJ", "als, wie"), "oh": ("INTJ", "oh"),
        "yeah": ("INTJ", "ja"), "okay": ("INTJ", "okay"),
        "by": ("ADP", "bei, von, durch"), "too": ("ADV", "auch, zu"),
        "to": ("ADP", "zu, nach"), "my": ("ADJ", "mein"),
        "up": ("ADV", "hinauf"), "down": ("ADV", "hinunter"),
    },
    "it": {
        "a": ("DET", "un, una"), "this": ("PRON", "questo, questa"),
        "all": ("ADJ", "tutto, tutti"),
        "will": ("VERB", "ausiliare del futuro"),
        "would": ("VERB", "ausiliare del condizionale"),
        "not": ("ADV", "non"), "no": ("ADV", "no"),
        "if": ("CCONJ", "se"), "well": ("ADV", "bene"),
        "can": ("VERB", "potere"), "could": ("VERB", "potrebbe"),
        "there": ("ADV", "lì, là"), "up": ("ADV", "su"),
        "one": ("NUM", "uno, una"), "as": ("CCONJ", "come, mentre"),
        "right": ("ADJ", "giusto, corretto"),
        "yes": ("INTJ", "sì"), "okay": ("INTJ", "va bene"),
        "my": ("ADJ", "mio, mia"), "to": ("ADP", "a, verso"),
    },
}
CURATED_SOURCE_GLOSSES = {
    "fr": {
        "pas": ("ADV", "not"), "ne": ("ADV", "not"),
        "que": ("PRON", "that, what"), "ton": ("DET", "your"),
        "au": ("ADP", "to the, at the"),
    },
    "de": {
        "sein": ("VERB", "to be"), "haben": ("VERB", "to have"),
        "ja": ("ADV", "yes"), "mir": ("PRON", "me"),
        "mich": ("PRON", "me"), "dich": ("PRON", "you"),
        "uns": ("PRON", "us"), "dir": ("PRON", "you"),
        "wenn": ("CCONJ", "if, when"), "nein": ("INTJ", "no"),
        "mal": ("ADV", "once, just"),
    },
    "it": {
        "essere": ("VERB", "to be"), "mi": ("PRON", "me"),
        "no": ("INTJ", "no"), "ti": ("PRON", "you"),
        "se": ("CCONJ", "if"), "sì": ("INTJ", "yes"),
        "signore": ("NOUN", "sir, gentleman"),
        "dovere": ("VERB", "must, to have to"),
        "dire": ("VERB", "to say"),
    },
}


def load_model(language: str):
    return spacy.load(MODELS[language], exclude=["parser", "ner"])


def frequency_path(output: Path, language: str) -> Path:
    return output / f"{language}_lemma_freq.csv"


def load_lemmas(output: Path, language: str) -> set[str]:
    with frequency_path(output, language).open(newline="", encoding="utf-8") as file:
        return {row["lemma"] for row in csv.DictReader(file)}


def build_frequency(output: Path, language: str) -> dict:
    url = f"https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018/{language}/{language}_50k.txt"
    source = output / "sources" / f"{language}_frequencywords.txt"
    source.parent.mkdir(parents=True, exist_ok=True)
    download_source(url, source)
    raw = source.read_bytes()
    forms = []
    for line in raw.decode("utf-8").splitlines():
        parts = line.rsplit(" ", 1)
        if len(parts) != 2:
            continue
        try:
            count = int(parts[1])
        except ValueError:
            continue
        forms.append((parts[0], count))
    nlp = load_model(language)
    totals: Counter[str] = Counter()
    for (surface, count), doc in zip(forms, nlp.pipe((form for form, _ in forms), batch_size=256)):
        if surface.lower().strip("'’") in CONTRACTION_FRAGMENTS.get(language, ()):
            continue
        words = [token for token in doc if not token.is_space and token.pos_ not in SKIP_POS]
        if len(words) != 1:
            continue
        lemma = words[0].lemma_.lower().strip()
        if lemma in CONTRACTION_FRAGMENTS.get(language, ()):
            continue
        if lemma and not any(char.isspace() for char in lemma) and any(char.isalpha() for char in lemma):
            totals[lemma] += count
    path = frequency_path(output, language)
    with path.open("w", newline="", encoding="utf-8") as file:
        writer = csv.writer(file)
        writer.writerow(["lemma", "frequency"])
        writer.writerows(sorted(totals.items(), key=lambda item: (-item[1], item[0])))
    print(f"{language}: {len(totals):,} frequency lemmas", flush=True)
    return {"url": url, "source_sha256": hashlib.sha256(raw).hexdigest(), "rows": len(totals),
            "model": MODELS[language], "model_version": nlp.meta.get("version")}


def build_pos(output: Path, language: str, stride: int, min_count: int) -> dict:
    lemmas = load_lemmas(output, language)
    url = f"https://object.pouta.csc.fi/OPUS-OpenSubtitles/v2018/mono/{language}.txt.gz"
    source = output / "sources" / f"{language}_opus.txt.gz"
    meta = download_source(url, source)
    nlp = load_model(language)
    counts: dict[str, Counter[str]] = defaultdict(Counter)
    sampled_tokens = 0
    lines_scanned = 0
    next_report = 1_000_000
    with gzip.open(source, "rb") as compressed:
        def sampled_lines():
            nonlocal lines_scanned
            for raw in compressed:
                lines_scanned += 1
                if lines_scanned % stride == 0:
                    line = raw.decode("utf-8", errors="replace").strip()
                    if line:
                        yield line

        for doc in nlp.pipe(sampled_lines(), batch_size=256):
            for token in doc:
                if token.is_space or token.pos_ in SKIP_POS:
                    continue
                lemma = token.lemma_.lower().strip()
                if lemma in lemmas:
                    counts[lemma][POS_FOLD.get(token.pos_, token.pos_)] += 1
                    sampled_tokens += 1
            if sampled_tokens >= next_report:
                print(f"{language}: tagged {sampled_tokens:,} tokens", flush=True)
                next_report += 1_000_000
    rows = 0
    path = output / f"{language}_lexeme_freq.csv"
    with path.open("w", newline="", encoding="utf-8") as file:
        writer = csv.writer(file)
        writer.writerow(["lemma", "pos", "pos_share"])
        for lemma in sorted(counts):
            total = sum(counts[lemma].values())
            if total < min_count:
                continue
            for pos, count in sorted(counts[lemma].items()):
                writer.writerow([lemma, pos, f"{count / total:.6f}"])
                rows += 1
    print(f"{language}: {rows:,} POS rows from {sampled_tokens:,} tokens", flush=True)
    return {**meta, "sample_stride": stride, "min_lemma_count": min_count,
            "lines_scanned": lines_scanned, "sampled_tokens": sampled_tokens, "rows": rows}


def load_pos(output: Path, language: str) -> dict[str, dict[str, float]]:
    shares: dict[str, dict[str, float]] = defaultdict(dict)
    with (output / f"{language}_lexeme_freq.csv").open(newline="", encoding="utf-8") as file:
        for row in csv.DictReader(file):
            shares[row["lemma"]][row["pos"]] = float(row["pos_share"])
    return shares


def glosses_for(entry: dict, target: str) -> list[str]:
    if "form-of" in entry.get("tags", []):
        return []
    found = []
    seen = set()
    for sense in entry.get("senses", []):
        if SKIP_TAGS.intersection(sense.get("tags", [])) or sense.get("form_of"):
            continue
        candidates = sense.get("glosses") or []
        if not candidates:
            continue
        gloss = re.sub(r"\s+", " ", candidates[-1]).strip()
        if not gloss or len(gloss) > 120 or FORM_GLOSS[target].match(gloss):
            continue
        normalized = gloss.casefold().rstrip(".;")
        if normalized not in seen:
            seen.add(normalized)
            found.append(gloss)
    return found


def build_senses(output: Path, edition: str, sources: tuple[str, ...]) -> dict[str, dict]:
    url = WIKTIONARY[edition]
    path = output / "sources" / f"{edition}wiktionary.jsonl.gz"
    meta = download_source(url, path)
    lemmas = {language: load_lemmas(output, language) for language in sources}
    senses: dict[str, dict[tuple[str, str], list[str]]] = {language: defaultdict(list) for language in sources}
    scanned = matched = 0
    print(f"Reading {path} for {', '.join(sources)} → {edition}", flush=True)
    with gzip.open(path, "rb") as compressed:
        for raw in compressed:
            scanned += 1
            if scanned % 1_000_000 == 0:
                print(f"  scanned {scanned:,}; matched {matched:,}", flush=True)
            try:
                entry = json.loads(raw)
            except json.JSONDecodeError:
                continue
            language = entry.get("lang_code")
            if language not in lemmas:
                continue
            lemma = str(entry.get("word", "")).lower()
            if lemma not in lemmas[language]:
                continue
            pos = POS_MAP.get(entry.get("pos", ""))
            if pos is None:
                continue
            glosses = glosses_for(entry, edition)
            if not glosses:
                continue
            key = (lemma, pos)
            existing = {gloss.casefold() for gloss in senses[language][key]}
            for gloss in glosses:
                if gloss.casefold() not in existing:
                    senses[language][key].append(gloss)
                    existing.add(gloss.casefold())
            matched += 1

    shares = {language: load_pos(output, language) for language in sources}
    reports = {}
    for language in sources:
        preferred_pos = {}
        curated = (CURATED_ENGLISH_GLOSSES.get(edition, {}) if language == "en"
                   else CURATED_SOURCE_GLOSSES.get(language, {}) if edition == "en" else {})
        for lemma, (pos, gloss) in curated.items():
            if lemma not in lemmas[language]:
                continue
            key = (lemma, pos)
            senses[language][key] = [gloss] + [
                existing for existing in senses[language][key]
                if existing.casefold() != gloss.casefold()
            ]
            preferred_pos[lemma] = pos
        by_lemma: dict[str, list[str]] = defaultdict(list)
        # Same-meaning pointers inherit their target's senses, pointer glosses ("alternative form of …") rank last and never make
        # a POS the primary when another POS has a real rank-1 sense.
        resolve_pointers(senses[language], edition)
        for key in senses[language]:
            senses[language][key] = order_senses(senses[language][key], edition)
        for lemma, pos in senses[language]:
            by_lemma[lemma].append(pos)
        primary = {
            lemma: preferred_pos.get(lemma) or min(
                [pos for pos in poses if not is_pointer_gloss(senses[language][(lemma, pos)][0], edition)] or poses,
                key=lambda pos: (-shares[language].get(lemma, {}).get(pos, 0), pos),
            )
            for lemma, poses in by_lemma.items()
        }
        output_path = output / f"{language}_{edition}_lemma_senses.csv"
        rows = 0
        with output_path.open("w", newline="", encoding="utf-8") as file:
            writer = csv.writer(file)
            writer.writerow(["lemma", "pos", "sense_rank", "translation", "is_primary_lemma"])
            for (lemma, pos), glosses in sorted(senses[language].items()):
                for rank, gloss in enumerate(glosses, 1):
                    writer.writerow([lemma, pos, rank, gloss, int(rank == 1 and primary[lemma] == pos)])
                    rows += 1
        reports[f"{language}_{edition}"] = {**meta, "entries_scanned": scanned,
                                            "entries_matched": matched, "sense_lemmas": len(by_lemma),
                                            "rows": rows}
        print(f"{language} → {edition}: {rows:,} sense rows over {len(by_lemma):,} lemmas", flush=True)
    return reports


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--stage", choices=("frequency", "pos", "senses", "manifest", "all"), default="all")
    parser.add_argument("--language", choices=LANGUAGES,
                        help="limit frequency/POS build to one source language")
    parser.add_argument("--output-dir", type=Path, default=DEFAULT_OUTPUT)
    parser.add_argument("--sample-stride", type=int, default=128)
    parser.add_argument("--min-pos-count", type=int, default=20)
    args = parser.parse_args()
    if args.sample_stride < 1 or args.min_pos_count < 1:
        parser.error("sample stride and minimum POS count must be positive")
    args.output_dir.mkdir(parents=True, exist_ok=True)
    manifest_path = args.output_dir / "multilingual_reference_manifest.json"
    manifest = json.loads(manifest_path.read_text()) if manifest_path.exists() else {}
    manifest["built_at"] = datetime.now(timezone.utc).isoformat()
    manifest["spacy_version"] = spacy.__version__
    languages = (args.language,) if args.language else LANGUAGES
    if args.stage in ("frequency", "all"):
        manifest.setdefault("frequency", {}).update(
            {language: build_frequency(args.output_dir, language) for language in languages})
    if args.stage in ("pos", "all"):
        manifest.setdefault("pos", {}).update(
            {language: build_pos(args.output_dir, language, args.sample_stride, args.min_pos_count)
             for language in languages})
    if args.stage in ("senses", "all"):
        reports = build_senses(args.output_dir, "en", LANGUAGES)
        for target in LANGUAGES:
            reports.update(build_senses(args.output_dir, target, ("en",)))
        manifest["senses"] = reports
    if args.stage == "manifest":
        for report_name in ("source_senses_report.json", "target_senses_report.json"):
            report_path = args.output_dir / report_name
            if report_path.exists():
                manifest.setdefault("senses", {}).update(json.loads(report_path.read_text()))
    files = [args.output_dir / f"{language}_{kind}.csv" for language in LANGUAGES
             for kind in ("lemma_freq", "lexeme_freq", "probe_lexemes", "lemma_pseudowords")]
    files += [args.output_dir / f"en_{kind}.csv" for kind in
              ("lemma_freq", "lexeme_freq", "probe_lexemes", "lemma_pseudowords")]
    pairs = [(language, "en") for language in LANGUAGES] + [("en", language) for language in LANGUAGES]
    files += [args.output_dir / f"{source}_{target}_lemma_senses.csv" for source, target in pairs]
    manifest["artifact_sha256"] = {path.name: hashlib.sha256(path.read_bytes()).hexdigest()
                                   for path in files if path.exists()}
    manifest_path.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n")
    print(f"Wrote {manifest_path}", flush=True)


if __name__ == "__main__":
    main()
