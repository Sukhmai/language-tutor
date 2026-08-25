"""Correct spaCy's Spanish lemma/POS annotations with Apertium readings.

spaCy's Spanish model is good at contextual POS tagging, but its edit-tree
lemmatizer can produce invalid lemmas for irregular verbs, clitic-attached
forms, and some invariant plural nouns. Apertium is a dictionary-grounded
morphological analyzer with explicit Spanish inflection paradigms, so it is
useful as a second opinion at this boundary.

The two systems have complementary strengths. We prefer an Apertium reading
compatible with spaCy's POS, while allowing an unambiguous Apertium reading
to repair a clearly wrong spaCy POS (for example ``decir`` tagged as a noun
or ``contigo`` tagged as a proper noun). Ambiguous readings remain with
spaCy's contextual tagger. A few dictionary conventions are normalized here:
contractions keep their lexical preposition (``al`` -> ``a``, ``del`` ->
``de``), and the existential ``hay`` is represented by the verb lemma
``haber``.

The runtime inspects every word-like surface so compounds and function words
are eligible, but the application policy remains conservative: pronoun
artifacts such as Apertium's internal ``prpers`` lemma and ordinary noun
lemmas are left with spaCy unless a clear repair rule applies.

``is_correction_candidate`` remains for the offline frequency builder's
conservative fallback validation.
"""

from dataclasses import dataclass
import re
import subprocess

AUTOMORF_BIN = "/usr/share/apertium/apertium-eng-spa/spa-eng.automorf.bin"

_ANALYSIS_LINE_RE = re.compile(r"^\^(.*?)/(.*)\$$")

# What may be handed to lt-proc, as a whitelist rather than a blacklist of
# its stream metacharacters. Apertium's stream format reserves ^ $ / < > { }
# [ ] @ \ and treats an unescaped one as a syntax error that fails the whole
# batch, and the set is easy to under-enumerate: Spanish gender-neutral
# spelling ("buen@", "cociner@s") and email addresses both turn up in real
# subtitle text and both break it. Since anything sent here is only ever
# looked up as a dictionary headword, "letters, optionally joined by an
# apostrophe or hyphen" loses nothing a Spanish lemma could match, and is
# immune to metacharacters nobody thought of.
_WORDLIKE_RE = re.compile(r"^[^\W\d_]+(?:['\u2019-][^\W\d_]+)*$", re.UNICODE)
_LEMMA_RE = re.compile(r"^([^<]+)")


@dataclass(frozen=True)
class ApertiumReading:
    lemma: str
    pos: str | None
    tags: tuple[str, ...]
    compound: bool


def _reading_pos(tags: tuple[str, ...]) -> str | None:
    """Maps first-morpheme Apertium tags to Universal Dependencies POS."""
    for tag in tags:
        if tag in {"vbser", "vblex"}:
            return "VERB"
        if tag == "n":
            return "NOUN"
        if tag == "adj":
            return "ADJ"
        if tag in {"cnjadv", "cnjsub"}:
            return "SCONJ"
        if tag == "cnjcoo":
            return "CCONJ"
        if tag == "adv":
            return "ADV"
        if tag == "det":
            return "DET"
        if tag == "prn":
            return "PRON"
        if tag == "pr":
            return "ADP"
        if tag == "ij":
            return "INTJ"
        if tag == "num":
            return "NUM"
        if tag == "part":
            return "PART"
    return None


def _parse_reading(reading: str) -> ApertiumReading | None:
    """Parses the first morpheme of one Apertium reading."""
    first_morpheme = reading.split("+", 1)[0]
    match = _LEMMA_RE.match(first_morpheme)
    if not match or match.group(1).startswith("*"):
        return None
    tags = tuple(re.findall(r"<([^>]+)>", first_morpheme))
    return ApertiumReading(
        match.group(1).lower(),
        _reading_pos(tags),
        tags,
        "+" in reading,
    )


def _parse_readings(readings: str) -> list[ApertiumReading]:
    """Parses every slash-separated Apertium reading for one surface."""
    return [
        parsed
        for raw in readings.split("/")
        if (parsed := _parse_reading(raw)) is not None
    ]


def _first_reading_lemma(readings: str) -> str | None:
    """Backwards-compatible helper returning Apertium's first lemma."""
    parsed = _parse_readings(readings)
    return parsed[0].lemma if parsed else None


def analyze_readings(surfaces: list[str]) -> list[list[ApertiumReading]]:
    """Batched Apertium analysis, preserving every reading and input order.

    Only word-like surfaces are sent (see _WORDLIKE_RE); anything else would
    risk an Apertium stream syntax error and comes back as an empty reading
    list, leaving the caller's spaCy annotation intact.
    """
    if not surfaces:
        return []

    sendable = [i for i, s in enumerate(surfaces) if _WORDLIKE_RE.match(s)]
    if not sendable:
        return [[] for _ in surfaces]

    result = subprocess.run(
        ["lt-proc", AUTOMORF_BIN],
        input="\n".join(surfaces[i] for i in sendable) + "\n",
        capture_output=True,
        text=True,
        check=True,
    )

    analyzed: list[list[ApertiumReading]] = []
    for line in result.stdout.splitlines():
        m = _ANALYSIS_LINE_RE.match(line)
        analyzed.append(_parse_readings(m.group(2)) if m else [])

    readings: list[list[ApertiumReading]] = [[] for _ in surfaces]
    for idx, entries in zip(sendable, analyzed):
        readings[idx] = entries
    return readings


def analyze_lemmas(surfaces: list[str]) -> list[str | None]:
    """Backwards-compatible view of Apertium's first lemma per surface."""
    return [entries[0].lemma if entries else None for entries in analyze_readings(surfaces)]


def is_correction_candidate(pos: str, surface: str, lemma: str) -> bool:
    """Verbs/auxiliaries (where the edit-tree lemmatizer's irregular-
    conjugation failures concentrate); any lemma already showing the
    space-separated clitic-artifact signature regardless of POS; or a
    noun/adjective/proper-noun whose lemma is exactly the surface form
    minus a trailing "s" -- the naive-plural-stripping pattern that breaks
    on invariant -s nouns (see module docstring)."""
    if pos in ("VERB", "AUX") or " " in lemma:
        return True
    if pos in ("NOUN", "PROPN", "ADJ") and lemma and surface.lower() == lemma + "s":
        return True
    return False


def strip_clitic_artifact(lemma: str) -> str:
    """Last-resort cleanup when Apertium doesn't recognize a token that
    still shows the clitic-artifact signature: a lemma containing a space
    is never valid as a single-token lemma regardless of source, so keep
    just the verb part spaCy did get right."""
    return lemma.split(" ", 1)[0]


def _pos_compatible(spacy_pos: str, apertium_pos: str | None) -> bool:
    if apertium_pos is None:
        return False
    if spacy_pos == apertium_pos:
        return True
    return {spacy_pos, apertium_pos} == {"AUX", "VERB"}


def _select_reading(
    spacy_pos: str,
    spacy_lemma: str,
    readings: list[ApertiumReading],
) -> ApertiumReading | None:
    """Chooses a safe reading and returns its (lemma, POS)."""
    if not readings:
        return None

    compatible = [reading for reading in readings if _pos_compatible(spacy_pos, reading.pos)]
    if compatible:
        same_lemma = [reading for reading in compatible if reading.lemma == spacy_lemma.lower()]
        selected = (same_lemma or compatible)[0]
        return selected

    distinct = {(reading.lemma, reading.pos) for reading in readings if reading.pos}
    if len(distinct) == 1:
        lemma, pos = next(iter(distinct))
        return next(reading for reading in readings if (reading.lemma, reading.pos) == (lemma, pos))

    return None


def _should_apply_reading(
    surface: str,
    spacy_pos: str,
    spacy_lemma: str,
    selected: ApertiumReading | None,
) -> bool:
    """Limits broad analysis to repairs that are safe without context."""
    if selected is None or selected.pos is None or selected.lemma == "prpers":
        return False

    candidate = is_correction_candidate(spacy_pos, surface, spacy_lemma)
    if candidate:
        return True

    # Contractions and attached pronouns expose a lexical preposition or
    # verb even when spaCy tags the whole surface as PROPN/PRON.
    if selected.compound and selected.pos in {"ADP", "VERB"}:
        return True

    # ADP readings are safe for the contraction/function-word path (al, del,
    # and prepositions such as con). Avoid rewriting ordinary noun lemmas.
    if spacy_pos == "ADP" and selected.pos == "ADP":
        return True

    # Apertium's interrogative marker makes these pronoun/adverb cases
    # unambiguous: cómo, dónde, and their inflected variants.
    if spacy_pos == "PRON" and selected.pos in {"ADV", "SCONJ"} and "itg" in selected.tags:
        return True

    # A surface equal to spaCy's lemma but tagged as a verb by Apertium is a
    # useful repair for bare infinitives and obvious finite forms (decir,
    # partir, mira, sea). Do not turn participial adjectives/nouns such as
    # cuñado or reservadas into verbs just because Apertium lacks their noun
    # reading.
    if (
        spacy_pos in {"NOUN", "ADJ", "PROPN"}
        and selected.pos == "VERB"
        and surface.lower() == spacy_lemma.lower()
        and "pp" not in selected.tags
    ):
        return True

    # If Apertium changes only the POS while keeping the same lemma, it can
    # resolve cases such as mismo/DET -> mismo/ADJ without changing the word
    # identity.
    return selected.lemma == spacy_lemma.lower()


def correct_annotations(
    surfaces: list[str], pos_tags: list[str], spacy_lemmas: list[str]
) -> tuple[list[str], list[str]]:
    """Returns corrected (lemmas, POS tags), preserving input order/length.

    Every word-like token is inspected so compounds and function words are
    eligible. An unambiguous Apertium reading may repair both a lemma and a
    bad spaCy POS; ambiguous readings are left to spaCy's contextual tagger.
    """
    if not (len(surfaces) == len(pos_tags) == len(spacy_lemmas)):
        raise ValueError("surfaces, pos_tags, and spacy_lemmas must have equal lengths")

    readings_by_token = analyze_readings(surfaces)
    lemmas = list(spacy_lemmas)
    corrected_pos = list(pos_tags)

    for idx, (surface, spacy_pos, spacy_lemma, readings) in enumerate(
        zip(surfaces, pos_tags, spacy_lemmas, readings_by_token)
    ):
        selected = _select_reading(spacy_pos, spacy_lemma, readings)
        if not _should_apply_reading(surface, spacy_pos, spacy_lemma, selected):
            if " " in lemmas[idx]:
                lemmas[idx] = strip_clitic_artifact(lemmas[idx])
            continue

        lemma = selected.lemma
        pos = selected.pos
        if surface.lower() == "hay" and lemma == "hay" and pos in {"AUX", "VERB"}:
            lemma = "haber"
        lemmas[idx] = lemma
        if _pos_compatible(spacy_pos, pos):
            corrected_pos[idx] = spacy_pos
        elif selected.compound and pos in {"ADP", "VERB"}:
            corrected_pos[idx] = pos
        elif (
            spacy_pos in {"NOUN", "ADJ", "PROPN"}
            and pos == "VERB"
            and "pp" not in selected.tags
        ) or (selected.lemma == spacy_lemma.lower() and pos != spacy_pos):
            corrected_pos[idx] = pos

    return lemmas, corrected_pos


def correct_lemmas(surfaces: list[str], pos_tags: list[str], spacy_lemmas: list[str]) -> list[str]:
    """Backwards-compatible lemma-only view of :func:`correct_annotations`."""
    lemmas, _ = correct_annotations(surfaces, pos_tags, spacy_lemmas)
    return lemmas
