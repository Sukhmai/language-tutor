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
  4. Entries whose head template identifies them as a non-lemma form are
     dropped. Sense-level "form-of" metadata is not sufficient: Wiktextract
     also uses it for lexical gender counterparts such as novia/novio. This
     keeps a verb-conjugation entry (e.g. "banco" as a form of "bancar")
     from polluting the noun "banco" while retaining real gendered lemmas.
  5. Archaic/dated/obsolete/rare-tagged senses are dropped -- this is a
     dictionary for casual spoken/subtitle content (see
     build_frequency_dict.py's source corpus), so senses a modern viewer
     is unlikely to need just add false ambiguity.
  6. Leading usage qualifiers are retained at the end of the gloss, and
     gender-counterpart prose is reduced to its concise English meaning.
  7. Remaining senses within a (lemma, pos) group are deduped by
     normalized gloss text, so near-duplicate wording doesn't inflate the
     ambiguity count for words that only really have one sense.

Known limitation: kaikki's "glosses" are Wiktionary-style definitions, not
always short translations -- common concrete nouns tend to come out short
("bank", "bench"), but some entries will still carry a full descriptive
gloss. Good enough as an instant-fill default (still no worse than the
previous single-sense dictionary), but worth a manual spot-check pass over
the highest-frequency lemmas before trusting this blindly in the UI.

Reads two inputs, neither of which this script produces: es_lemma_freq.csv
(build_frequency_dict.py) supplies the lemma universe, and es_lexeme_freq.csv
(build_lexeme_freq_dict.py) supplies the per-POS corpus shares that decide
is_primary_lemma -- which lexeme a context-free probe treats as the lemma's
onboarding target. Without the second file the primary falls back to
Wiktionary entry order, which is arbitrary and lands on the letter-name noun
for "de" and "a". This script itself has no spaCy dependency, just stdlib
(urllib, gzip, json, csv):

    python scripts/build_sense_dict.py

Downloads ~2.8GB compressed (streamed, not written to disk) and takes a
while -- only needs to be re-run if the source dump or es_lemma_freq.csv
changes. To recompute just is_primary_lemma against a rebuilt
es_lexeme_freq.csv, use --from-csv, which skips the download entirely:

    python scripts/build_sense_dict.py --from-csv
"""

import argparse
from collections import Counter
import csv
import gzip
import json
import re
import urllib.request
from pathlib import Path

try:  # run as a script (scripts/ on sys.path) or imported as scripts.* in tests
    from sense_pointers import is_pointer_gloss, order_senses, resolve_pointers
except ImportError:
    from scripts.sense_pointers import is_pointer_gloss, order_senses, resolve_pointers

DUMP_URL = "https://kaikki.org/dictionary/raw-wiktextract-data.jsonl.gz"
DATA_DIR = Path(__file__).resolve().parent.parent.parent / "data"
FREQ_CSV_PATH = DATA_DIR / "es_lemma_freq.csv"
LEXEME_FREQ_CSV_PATH = DATA_DIR / "es_lexeme_freq.csv"
OUTPUT_PATH = DATA_DIR / "es_lemma_senses.csv"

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
    # spaCy tags "ese" PRON about two thirds of the time (the unaccented
    # spelling is now standard for the pronoun), but kaikki's only PRON
    # gloss is the pointer "alternative spelling of ése" -- a real entry,
    # just a useless one to read. VARIANT_GLOSS_RE keeps choose_primary off
    # it, which is why the primary is DET, but the PRON lexeme itself still
    # needs a gloss for the majority of "ese" tokens. Same word, same sense
    # as the DET below.
    ("ese", "PRON"): "that",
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
    # spaCy tags "sí" INTJ about half the time and ADV the other half, but
    # kaikki's first INTJ sense is the phone-answering one and its plain
    # "yes" gloss sits under PART, which the tagger never emits -- so the
    # primary lands on "hello?" for the 31st most common word in Spanish.
    ("sí", "INTJ"): "yes",
}

# Moves a leading Wiktionary qualifier to the end of the learner-facing
# gloss. Dropping it made a regional definition look universal -- notably
# novia's Salvadoran pastry sense. Keeping it inline avoids a schema change
# while preserving information the contextual resolver and learner both need.
LEADING_QUALIFIER_RE = re.compile(r"^\(([^)]*)\)\s*")

# Wiktionary commonly defines a gendered noun through its counterpart, e.g.
# "female equivalent of novio, girlfriend". Wiktextract marks that as
# form-of even though the entry itself is a real lemma. The useful concise
# translation is the text after the comma; the counterpart relationship is
# dictionary structure, not learner-facing meaning.
GENDER_EQUIVALENT_RE = re.compile(
    r"^(?:female|male) equivalent of [^,;]+[,;]\s*(.+)$", re.I
)
NONLEMMA_HEAD_RE = re.compile(
    r"\b(?:verb|noun|adjective|adverb|pronoun|determiner|participle) form\b",
    re.I,
)


class BuildStats:
    def __init__(self) -> None:
        self.counts: Counter[str] = Counter()

    def report(self) -> None:
        if not self.counts:
            return
        print("Sense filtering summary:")
        for reason, count in sorted(self.counts.items()):
            print(f"  {reason}: {count}")

# Glosses that point at another entry instead of defining anything --
# "alternative spelling of ése", "misspelling of echo". The entry classifier
# drops most of these as non-lemmas, but a stubborn minority
# arrive as plain glosses. They are never useful to a learner, so they must
# not win a lemma's primary lexeme; they are still kept as senses, since for
# a lemma that *is* a misspelling ("aqui", "tambien") the pointer is the
# only entry there is, and dropping it would leave those tokens with no
# lexeme to attach to at all.
VARIANT_GLOSS_RE = re.compile(
    r"^((alternative|alternate|obsolete|archaic|superseded|common)\s+)*"
    r"(spelling|form|misspelling)\s+of\b|^eye dialect of\b",
    re.I,
)

# Hand-picked primary POS, overriding corpus share. Share is the right
# default -- it is what stops the letter-name noun winning "de" -- but it
# answers "which reading appears most" when the primary answers "which
# reading is this lemma's onboarding target". Those come apart for a word
# whose commonest use is a discourse marker: "bueno" is INTJ "okay; fine"
# in 60% of subtitle occurrences against ADJ "good"'s 39%, and a learner
# meeting the lemma for the first time should be shown "good". Only for
# lemmas where share picks a defensible-but-wrong reading; a lemma whose
# entries are simply mis-glossed belongs in CLOSED_CLASS_TRANSLATIONS
# instead.
PRIMARY_POS_OVERRIDES: dict[str, str] = {
    "bueno": "ADJ",
}

# A pos winning the primary on a sliver of a lemma's occurrences is noise,
# not evidence -- it usually means the tag the tagger actually emits has no
# dictionary entry at all (spaCy calls "dónde" a PRON, which kaikki does not
# have, leaving NOUN's 3.8% to win by default). Below this, fall back to
# dictionary entry order instead of trusting the number.
MIN_PRIMARY_SHARE = 0.05


def load_target_lemmas() -> set[str]:
    with FREQ_CSV_PATH.open(newline="", encoding="utf-8") as f:
        reader = csv.reader(f)
        next(reader)  # header
        return {row[0] for row in reader if row}


def load_pos_shares() -> dict[str, dict[str, float]]:
    """lemma -> {pos: share of that lemma's corpus occurrences}, from
    build_lexeme_freq_dict.py. Empty when the file hasn't been built yet, in
    which case primary selection falls back to dictionary entry order."""
    if not LEXEME_FREQ_CSV_PATH.exists():
        print(f"WARNING: {LEXEME_FREQ_CSV_PATH} not found -- is_primary_lemma will "
              "fall back to kaikki entry order, which is arbitrary. Run "
              "build_lexeme_freq_dict.py first.")
        return {}
    shares: dict[str, dict[str, float]] = {}
    with LEXEME_FREQ_CSV_PATH.open(newline="", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            shares.setdefault(row["lemma"], {})[row["pos"]] = float(row["pos_share"])
    print(f"Loaded per-POS shares for {len(shares)} lemmas from {LEXEME_FREQ_CSV_PATH}")
    return shares


def choose_primary(
    lemma: str,
    available: list[str],
    shares: dict[str, dict[str, float]],
    first_pos: str | None,
    rank1_gloss: dict[str, str],
) -> str:
    """The lemma's single onboarding target, used wherever there is no
    occurrence to disambiguate against.

    Corpus share decides it when we have real evidence: kaikki's entry order
    puts the letter-name noun first for "de" and "a", which is the least
    useful reading of two of the most frequent words in the language.

    PRIMARY_POS_OVERRIDES short-circuits all of this when it names a POS
    the dictionary actually has senses for.

    Three things narrow the field before share is consulted. Only POS the
    dictionary has senses for are eligible, since a primary with no gloss is
    not a usable target. Among those, POS whose top gloss merely points at
    another entry are set aside when any real definition exists, so "ese"
    lands on DET "that" rather than PRON "alternative spelling of ése".
    And a winner must clear MIN_PRIMARY_SHARE, or the number is noise and
    entry order is the better guess.

    Falls back to entry order, then to the alphabetically first candidate --
    that last step matters for lemmas whose only rows come from
    CLOSED_CLASS_TRANSLATIONS (e.g. "el", "lo"), which never appear in
    first_pos_by_lemma at all and would otherwise get no primary."""
    override = PRIMARY_POS_OVERRIDES.get(lemma)
    if override in available:
        return override

    defined = [
        pos for pos in available
        if not (VARIANT_GLOSS_RE.match(rank1_gloss.get(pos, "")) or is_pointer_gloss(rank1_gloss.get(pos, ""), "en"))
    ]
    candidates = defined or available

    lemma_shares = shares.get(lemma)
    if lemma_shares:
        # Highest share wins; ties break alphabetically so the output is
        # reproducible across runs.
        best = min(candidates, key=lambda pos: (-lemma_shares.get(pos, 0.0), pos))
        if lemma_shares.get(best, 0.0) >= MIN_PRIMARY_SHARE:
            return best
    if first_pos in candidates:
        return first_pos
    return sorted(candidates)[0]


def clean_gloss(gloss: str) -> str:
    qualifier = ""
    match = LEADING_QUALIFIER_RE.match(gloss)
    if match:
        qualifier = match.group(1).strip()
        gloss = gloss[match.end():]

    gloss = gloss.strip()
    gender_match = GENDER_EQUIVALENT_RE.match(gloss)
    if gender_match:
        gloss = gender_match.group(1).strip()

    if qualifier and gloss:
        return f"{gloss} ({qualifier})"
    return gloss


def is_nonlemma_entry(entry: dict) -> bool:
    """Whether an entire Wiktextract entry represents an inflected form.

    Entry-level head templates distinguish a lexical gender counterpart from
    a conjugation/plural reliably. If a dump lacks template metadata, retain
    the old conservative fallback only when every sense is form-of.
    """
    templates = entry.get("head_templates", [])
    saw_lemma_template = False
    for template in templates:
        name = str(template.get("name", "")).strip().lower()
        args = template.get("args") or {}
        label = " ".join(
            str(value) for key, value in sorted(args.items()) if str(key) != "1"
        ).lower()
        expansion = str(template.get("expansion", "")).lower()

        if any(NONLEMMA_HEAD_RE.search(value) for value in (name, label, expansion)):
            return True
        if name.startswith("es-") and name not in {"es-conj"}:
            saw_lemma_template = True

    if saw_lemma_template:
        return False

    senses = entry.get("senses", [])
    return bool(senses) and all(
        "form-of" in set(sense.get("tags", [])) or "form_of" in sense
        for sense in senses
    )


def extract_senses(entry: dict, stats: BuildStats | None = None) -> list[str]:
    """Cleaned, deduped, ordered glosses for one kaikki entry (one pos of
    one lemma), with inflected-form and archaic/rare senses dropped."""
    seen: set[str] = set()
    glosses: list[str] = []
    nonlemma = is_nonlemma_entry(entry)
    for sense in entry.get("senses", []):
        tags = set(sense.get("tags", []))
        if nonlemma and ("form-of" in tags or "form_of" in sense):
            if stats:
                stats.counts["non-lemma form senses dropped"] += 1
            continue
        if tags & SKIP_SENSE_TAGS:
            if stats:
                stats.counts["dated/rare senses dropped"] += 1
            continue
        # Wiktextract's normalized glosses omit leading labels while
        # raw_glosses retains them (e.g. "(El Salvador)"). Prefer the raw
        # text so clean_gloss can preserve that information.
        raw_glosses = sense.get("raw_glosses") or sense.get("glosses")
        if not raw_glosses:
            if stats:
                stats.counts["senses without gloss dropped"] += 1
            continue
        gloss = clean_gloss(raw_glosses[-1])
        if not gloss:
            continue
        key = gloss.lower()
        if key in seen:
            if stats:
                stats.counts["duplicate senses dropped"] += 1
            continue
        seen.add(key)
        glosses.append(gloss)
        if stats and ("form-of" in tags or "form_of" in sense):
            stats.counts["lexical form-of senses retained"] += 1
    return glosses


def build_from_dump(target_lemmas: set[str]) -> tuple[dict[tuple[str, str], list[str]], dict[str, str]]:
    """Streams the kaikki dump into (lemma, pos) -> glosses, plus each
    lemma's first usable POS in Wiktionary entry order (captured before the
    output is sorted, and used only as a fallback when the corpus sample has
    no split for the lemma -- see choose_primary)."""
    senses_by_key: dict[tuple[str, str], list[str]] = {}
    first_pos_by_lemma: dict[str, str] = {}

    print(f"Streaming {DUMP_URL} ...")
    seen_lines = 0
    matched_entries = 0
    stats = BuildStats()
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

            glosses = extract_senses(entry, stats)
            if not glosses:
                continue

            key = (lemma, pos)
            first_pos_by_lemma.setdefault(lemma, pos)
            existing = senses_by_key.setdefault(key, [])
            for gloss in glosses:
                if gloss.lower() not in {g.lower() for g in existing}:
                    existing.append(gloss)
            matched_entries += 1

    print(f"Scanned {seen_lines} lines, matched {matched_entries} entries, {len(senses_by_key)} (lemma, pos) pairs")
    stats.report()
    return senses_by_key, first_pos_by_lemma


def load_existing_output() -> tuple[dict[tuple[str, str], list[str]], dict[str, str]]:
    """Reads a previously written es_lemma_senses.csv back into the same
    shape build_from_dump returns, so --from-csv can recompute the flag
    column without re-streaming a 2.8 GB dump. The old is_primary_lemma
    marks the POS that won on entry order, which is exactly the fallback
    signal choose_primary wants."""
    senses_by_key: dict[tuple[str, str], list[str]] = {}
    first_pos_by_lemma: dict[str, str] = {}
    with OUTPUT_PATH.open(newline="", encoding="utf-8") as f:
        for row in csv.DictReader(f):
            key = (row["lemma"], row["pos"])
            senses_by_key.setdefault(key, []).append(row["translation"])
            if row["is_primary_lemma"] == "1":
                first_pos_by_lemma.setdefault(row["lemma"], row["pos"])
    print(f"Loaded {len(senses_by_key)} (lemma, pos) pairs from {OUTPUT_PATH}")
    return senses_by_key, first_pos_by_lemma


def restrict_to_target_lemmas(
    senses_by_key: dict[tuple[str, str], list[str]],
    first_pos_by_lemma: dict[str, str],
    target_lemmas: set[str],
) -> None:
    """Drops stale rows after the frequency universe has been rebuilt.

    The inexpensive ``--from-csv`` route normally only recomputes primary
    flags. It also needs this restriction after spelling-variant
    normalization: a variant such as ``tí`` is intentionally no longer in
    es_lemma_freq.csv, so retaining its old sense row would let it be seeded
    as a dictionary lexeme despite having no frequency entry.
    """
    stale = [key for key in senses_by_key if key[0] not in target_lemmas]
    for key in stale:
        del senses_by_key[key]
    for lemma in list(first_pos_by_lemma):
        if lemma not in target_lemmas:
            del first_pos_by_lemma[lemma]
    if stale:
        print(f"Dropped {len(stale)} stale (lemma, pos) pairs outside the frequency universe")


def apply_closed_class_overrides(
    senses_by_key: dict[tuple[str, str], list[str]], target_lemmas: set[str]
) -> None:
    """Hand-curated glosses win over kaikki. Applied on both build paths so a
    curation fix lands via --from-csv without re-streaming the dump. An
    override can create a (lemma, pos) kaikki never supplied -- that is how
    "el" and "lo" have any row at all -- but only inside the target lemma
    universe, since anything outside it has no lemma_frequencies row to
    attach to."""
    overridden = 0
    for key, translation in CLOSED_CLASS_TRANSLATIONS.items():
        lemma, _ = key
        if lemma not in target_lemmas:
            continue
        senses_by_key[key] = [translation]
        overridden += 1
    print(f"Applied {overridden} closed-class overrides")


def write_output(
    senses_by_key: dict[tuple[str, str], list[str]],
    first_pos_by_lemma: dict[str, str],
    shares: dict[str, dict[str, float]],
) -> None:
    # Same-meaning pointers inherit their target's definitions ("alternative
    # form of quizá" -> "perhaps"), then empty pointers ("past participle of
    # perder") rank after real senses, so sense_rank=1 and the primary choice
    # below see a definition when there is one (sense_pointers.py).
    resolved = resolve_pointers(senses_by_key, "en")
    print(f"Resolved {resolved} pointer-only lexemes to their target's senses")
    for key, glosses in senses_by_key.items():
        senses_by_key[key] = order_senses(glosses, "en")
    pos_by_lemma: dict[str, list[str]] = {}
    for lemma, pos in senses_by_key:
        pos_by_lemma.setdefault(lemma, []).append(pos)

    primary_by_lemma = {
        lemma: choose_primary(
            lemma,
            available,
            shares,
            first_pos_by_lemma.get(lemma),
            {pos: senses_by_key[(lemma, pos)][0] for pos in available},
        )
        for lemma, available in pos_by_lemma.items()
    }
    reordered = sum(
        1 for lemma, primary in primary_by_lemma.items()
        if first_pos_by_lemma.get(lemma) != primary
    )
    print(f"Chose a primary for {len(primary_by_lemma)} lemmas ({reordered} differ from entry order)")

    OUTPUT_PATH.parent.mkdir(parents=True, exist_ok=True)
    with OUTPUT_PATH.open("w", newline="", encoding="utf-8") as f:
        writer = csv.writer(f)
        writer.writerow(["lemma", "pos", "sense_rank", "translation", "is_primary_lemma"])
        for (lemma, pos), glosses in sorted(senses_by_key.items()):
            for rank, gloss in enumerate(glosses, start=1):
                primary = int(rank == 1 and primary_by_lemma[lemma] == pos)
                writer.writerow([lemma, pos, rank, gloss, primary])

    print(f"Wrote {OUTPUT_PATH}")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--from-csv", action="store_true",
        help="recompute only is_primary_lemma over the existing "
             "es_lemma_senses.csv instead of re-streaming the kaikki dump. The "
             "flag is a pure function of data already in that file plus "
             "es_lexeme_freq.csv, so the glosses cannot change.",
    )
    args = parser.parse_args()

    shares = load_pos_shares()
    target_lemmas = load_target_lemmas()
    print(f"Loaded {len(target_lemmas)} target lemmas from {FREQ_CSV_PATH}")

    if args.from_csv:
        senses_by_key, first_pos_by_lemma = load_existing_output()
        restrict_to_target_lemmas(senses_by_key, first_pos_by_lemma, target_lemmas)
        apply_closed_class_overrides(senses_by_key, target_lemmas)
        write_output(senses_by_key, first_pos_by_lemma, shares)
        return

    senses_by_key, first_pos_by_lemma = build_from_dump(target_lemmas)

    apply_closed_class_overrides(senses_by_key, target_lemmas)

    write_output(senses_by_key, first_pos_by_lemma, shares)


if __name__ == "__main__":
    main()
