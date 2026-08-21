"""One-off offline script: builds data/es_lemma_senses.csv.

Streams kaikki.org's raw Wiktextract dump (structured data extracted from
English Wiktionary, CC BY-SA/GFDL -- https://kaikki.org/dictionary/) and
keeps only the Spanish-language entries. Unlike the old single-sense
Apertium-based build_translation_dict.py (removed), this keeps every
distinct sense per (lemma, pos) rather than picking one -- HandleAnalyze
uses sense_rank=1 as the instant default translation, and any (lemma, pos)
left with more than one sense after this script's cleanup is genuinely
ambiguous, resolved at read time by an LLM call instead of the dictionary
(see backend/internal/text/handlers.go's lookupSenses/HandleTranslate).

Filtering, in order:
  1. Only Spanish-language entries (lang == "Spanish").
  2. Only words already in data/es_lemma_freq.csv -- that file is already
     lemmatized with the same spaCy pipeline used at runtime, so scoping to
     it both keeps this script's output small and guarantees every lemma
     here is a real analyzer lemma, not a Wiktionary headword spelling that
     happens not to be one (e.g. a conjugated form Wiktionary gives its own
     page).
  3. pos is mapped to the Universal POS tags spaCy's es_core_news_md
     produces (tok.pos_, see analyzer/server.py) -- entries with an
     unmapped pos are dropped rather than guessed at.
  4. Senses tagged (or shaped) as an inflected form of a different
     headword -- tags containing "form-of", or a "form_of" key -- are
     dropped. This is what keeps a verb-conjugation page (e.g. "banco" as
     a form of "bancar") from polluting the noun "banco"'s sense list; it
     also drops plural/inflected noun and adjective form pages the same
     way.
  5. Archaic/dated/obsolete/rare-tagged senses are dropped -- this is a
     dictionary for casual spoken/subtitle content (see
     build_frequency_dict.py's source corpus), so senses a modern viewer
     is unlikely to need just add false ambiguity.
  6. Remaining senses within a (lemma, pos) group are deduped by
     normalized gloss text, so near-duplicate wording doesn't inflate the
     ambiguity count for words that only really have one sense.

Known limitation: kaikki's "glosses" are Wiktionary-style definitions, not
always short translations -- common concrete nouns tend to come out short
("bank", "bench"), but some entries will still carry a full descriptive
gloss. Good enough as an instant-fill default (still no worse than the
previous single-sense dictionary), but worth a manual spot-check pass over
the highest-frequency lemmas before trusting this blindly in the UI.

Must be run where spaCy is available only insofar as build_frequency_dict.py
must already have produced data/es_lemma_freq.csv -- this script itself has
no spaCy dependency, just stdlib (urllib, gzip, json, csv):

    python scripts/build_sense_dict.py

Downloads ~2.8GB compressed (streamed, not written to disk) and takes a
while -- only needs to be re-run if the source dump or es_lemma_freq.csv
changes.
"""

import csv
import gzip
import json
import re
import urllib.request
from pathlib import Path

DUMP_URL = "https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz"
FREQ_CSV_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_lemma_freq.csv"
OUTPUT_PATH = Path(__file__).resolve().parent.parent.parent / "data" / "es_lemma_senses.csv"

# kaikki's lowercase pos strings -> the Universal POS tags spaCy's
# es_core_news_md assigns (tok.pos_). Entries whose pos isn't a key here are
# dropped -- deliberately narrow rather than guessed at, since a wrong
# mapping would silently attach the wrong dictionary entry to a token.
POS_MAP = {
    "noun": "NOUN",
    "verb": "VERB",
    "adj": "ADJ",
    "adv": "ADV",
    "pron": "PRON",
    "det": "DET",
    "num": "NUM",
    "intj": "INTJ",
    "prep": "ADP",
    "conj": "CCONJ",
    "proper noun": "PROPN",
    "name": "PROPN",
    "particle": "PART",
}

SKIP_SENSE_TAGS = {"archaic", "dated", "obsolete", "rare", "historical"}

# Closed-class words (pronouns, determiners, prepositions, conjunctions)
# override whatever kaikki gives, keyed by (lemma, pos). Wiktionary's
# glosses for this class are inconsistently formatted -- sometimes a short
# form first, sometimes buried after a semicolon, sometimes nothing but a
# full grammatical description (e.g. "yo" -> "first-person singular pronoun
# in the nominative case; I") -- so no text heuristic reliably extracts a
# clean gloss across all of them. This class is also small and closed (a
# few dozen words cover the vast majority of real usage), so hand-curating
# is both tractable and more reliable than parsing Wiktionary's prose. Each
# entry is always treated as a single, unambiguous sense -- these words
# don't carry the kind of lexical ambiguity the sense-count/LLM path exists
# for, only grammatical variation the analyzer's morphology fields already
# capture (person/number/etc., see text_tokens.tense/mood/person/number).
CLOSED_CLASS_TRANSLATIONS: dict[tuple[str, str], str] = {
    ("yo", "PRON"): "I",
    ("tú", "PRON"): "you",
    ("usted", "PRON"): "you (formal)",
    ("él", "PRON"): "he",
    ("ella", "PRON"): "she",
    ("nosotros", "PRON"): "we",
    ("nosotras", "PRON"): "we",
    ("vosotros", "PRON"): "you all",
    ("vosotras", "PRON"): "you all",
    ("ellos", "PRON"): "they",
    ("ellas", "PRON"): "they",
    ("ustedes", "PRON"): "you all (formal)",
    ("me", "PRON"): "me / myself",
    ("te", "PRON"): "you / yourself",
    ("se", "PRON"): "himself / herself / themselves",
    ("nos", "PRON"): "us / ourselves",
    ("os", "PRON"): "you all / yourselves",
    ("lo", "PRON"): "him / it",
    ("la", "PRON"): "her / it",
    ("le", "PRON"): "to him / to her",
    ("los", "PRON"): "them",
    ("las", "PRON"): "them",
    ("les", "PRON"): "to them",
    ("que", "PRON"): "that / which / who",
    ("quien", "PRON"): "who",
    ("cual", "PRON"): "which",
    ("esto", "PRON"): "this",
    ("eso", "PRON"): "that",
    ("aquello", "PRON"): "that (over there)",
    ("mí", "PRON"): "me",
    ("ti", "PRON"): "you",
    ("el", "DET"): "the",
    ("la", "DET"): "the",
    ("los", "DET"): "the",
    ("las", "DET"): "the",
    ("un", "DET"): "a / an",
    ("una", "DET"): "a / an",
    ("unos", "DET"): "some",
    ("unas", "DET"): "some",
    ("mi", "DET"): "my",
    ("tu", "DET"): "your",
    ("su", "DET"): "his / her / their / your (formal)",
    ("nuestro", "DET"): "our",
    ("vuestro", "DET"): "your (plural)",
    ("este", "DET"): "this",
    ("ese", "DET"): "that",
    ("aquel", "DET"): "that (over there)",
    ("de", "ADP"): "of / from",
    ("a", "ADP"): "to / at",
    ("en", "ADP"): "in / on / at",
    ("con", "ADP"): "with",
    ("por", "ADP"): "for / by / through",
    ("para", "ADP"): "for / in order to",
    ("sin", "ADP"): "without",
    ("sobre", "ADP"): "on / about",
    ("entre", "ADP"): "between / among",
    ("hacia", "ADP"): "toward",
    ("hasta", "ADP"): "until / up to",
    ("desde", "ADP"): "since / from",
    ("ante", "ADP"): "before / facing",
    ("bajo", "ADP"): "under",
    ("contra", "ADP"): "against",
    ("durante", "ADP"): "during",
    ("según", "ADP"): "according to",
    ("tras", "ADP"): "after / behind",
    ("y", "CCONJ"): "and",
    ("o", "CCONJ"): "or",
    ("pero", "CCONJ"): "but",
    ("sino", "CCONJ"): "but rather",
    ("ni", "CCONJ"): "nor",
    ("aunque", "SCONJ"): "although",
    ("porque", "SCONJ"): "because",
    ("si", "SCONJ"): "if",
    ("pues", "SCONJ"): "since / well",
    ("mientras", "SCONJ"): "while",
    ("como", "SCONJ"): "as / like",
    ("cuando", "SCONJ"): "when",
    ("que", "SCONJ"): "that",
    # spaCy's es_core_news_md tags these as DET/ADJ/NOUN depending on
    # syntactic position (e.g. a quantifier-like adjective before a plural
    # noun gets DET), but kaikki only ever gives them the lexical-category
    # pos below -- same word, same core sense, just a different UD tag for
    # the same reason AUX/VERB splits (see senseIndex.lookup in
    # internal/text/handlers.go). Only added where the existing pos's
    # gloss is already a single, unambiguous sense; a lemma like "mismo"
    # whose ADJ sense is genuinely multi-way ambiguous is deliberately left
    # alone here so those tokens still get the LLM's contextual pick.
    ("diferente", "DET"): "different",
    ("distinto", "DET"): "distinct",
    ("otro", "ADJ"): "other, another",
    ("tal", "NOUN"): "such",
}

# Strips a leading Wiktionary parenthetical qualifier, e.g.
# "(figurative) A person or thing regarded as ..." -> "A person or thing
# regarded as ...". Only the first one -- glosses rarely stack more than
# one, and stripping every parenthetical would also eat ones that are part
# of the actual definition (e.g. "(of a person)").
LEADING_QUALIFIER_RE = re.compile(r"^\([^)]*\)\s*")


def load_target_lemmas() -> set[str]:
    with FREQ_CSV_PATH.open(newline="", encoding="utf-8") as f:
        reader = csv.reader(f)
        next(reader)  # header
        return {row[0] for row in reader if row}


def clean_gloss(gloss: str) -> str:
    return LEADING_QUALIFIER_RE.sub("", gloss).strip()


def extract_senses(entry: dict) -> list[str]:
    """Cleaned, deduped, ordered glosses for one kaikki entry (one pos of
    one lemma), with inflected-form and archaic/rare senses dropped."""
    seen: set[str] = set()
    glosses: list[str] = []
    for sense in entry.get("senses", []):
        tags = set(sense.get("tags", []))
        if "form-of" in tags or "form_of" in sense:
            continue
        if tags & SKIP_SENSE_TAGS:
            continue
        raw_glosses = sense.get("glosses")
        if not raw_glosses:
            continue
        gloss = clean_gloss(raw_glosses[-1])
        if not gloss:
            continue
        key = gloss.lower()
        if key in seen:
            continue
        seen.add(key)
        glosses.append(gloss)
    return glosses


def main() -> None:
    target_lemmas = load_target_lemmas()
    print(f"Loaded {len(target_lemmas)} target lemmas from {FREQ_CSV_PATH}")

    # (lemma, pos) -> ordered list of cleaned glosses, accumulated across
    # every matching kaikki entry (a lemma can have more than one kaikki
    # entry for the same pos, e.g. separate etymology sections).
    senses_by_key: dict[tuple[str, str], list[str]] = {}
    # Kaikki preserves Wiktionary's entry order. Capture the first usable POS
    # before the output is sorted for deterministic diffs: context-free probe
    # onboarding needs an explicit source-derived primary lexeme, never the
    # alphabetical ordering of UD POS labels.
    primary_pos_by_lemma: dict[str, str] = {}

    print(f"Streaming {DUMP_URL} ...")
    seen_lines = 0
    matched_entries = 0
    with urllib.request.urlopen(DUMP_URL) as resp, gzip.GzipFile(fileobj=resp) as gz:
        for raw_line in gz:
            seen_lines += 1
            if seen_lines % 2_000_000 == 0:
                print(f"  ...{seen_lines} lines scanned, {matched_entries} matched entries so far")
            try:
                entry = json.loads(raw_line)
            except json.JSONDecodeError:
                continue
            if entry.get("lang") != "Spanish":
                continue
            lemma = entry.get("word")
            if lemma not in target_lemmas:
                continue
            pos = POS_MAP.get(entry.get("pos", ""))
            if pos is None:
                continue

            glosses = extract_senses(entry)
            if not glosses:
                continue

            key = (lemma, pos)
            primary_pos_by_lemma.setdefault(lemma, pos)
            existing = senses_by_key.setdefault(key, [])
            for gloss in glosses:
                if gloss.lower() not in {g.lower() for g in existing}:
                    existing.append(gloss)
            matched_entries += 1

    print(f"Scanned {seen_lines} lines, matched {matched_entries} entries, {len(senses_by_key)} (lemma, pos) pairs")

    overridden = 0
    for key, translation in CLOSED_CLASS_TRANSLATIONS.items():
        lemma, _ = key
        if lemma not in target_lemmas:
            continue
        senses_by_key[key] = [translation]
        overridden += 1
    print(f"Applied {overridden} closed-class overrides")

    OUTPUT_PATH.parent.mkdir(parents=True, exist_ok=True)
    with OUTPUT_PATH.open("w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["lemma", "pos", "sense_rank", "translation", "is_primary_lemma"])
        for (lemma, pos), glosses in sorted(senses_by_key.items()):
            for rank, gloss in enumerate(glosses, start=1):
                writer.writerow([lemma, pos, rank, gloss, int(rank == 1 and primary_pos_by_lemma.get(lemma) == pos)])

    print(f"Wrote {OUTPUT_PATH}")


if __name__ == "__main__":
    main()
