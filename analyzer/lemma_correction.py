"""Corrects two known failure modes of spaCy's es_core_news_md lemmatizer,
using Apertium's dictionary-grounded Spanish morphological analyzer as
ground truth wherever it recognizes the surface form.

es_core_news_md's lemmatizer is a statistical "edit-tree" model: trained on
the UD Spanish-AnCora treebank, it learns a small vocabulary of string-edit
patterns keyed to a token's predicted POS/morphology, then a classifier
picks which edit to apply at inference time. Two situations break this,
and neither is fixed by giving the model full sentence context:

1. Clitic-attached infinitives ("hacerlo", "decírselo", "echarme"). AnCora
   annotates these as multi-word tokens -- the verb gets its own lemma, the
   enclitic pronoun gets lemmatized separately to its base pronoun (lo/se/me
   -> él/él/yo). spaCy's Spanish tokenizer doesn't split most of these into
   two tokens, but the edit-tree classifier still replays the training-time
   *split* annotation onto the single unsplit token, literally concatenating
   "hacer" + " " + "él" into one string. It's not random corruption --  it's
   reproducing a two-token annotation onto a token that was never split.

2. Irregular stems ("dijiste", preterite of decir). The classifier has too
   little training coverage of the irregular pattern, so it falls back to
   the closest *regular* verb edit-tree -- stripping what looks like a
   person/tense suffix and appending "-ar", producing garbage like
   "dijistar"/"dijistir".

Apertium's Spanish analyzer (part of the apertium-eng-spa package, see
Dockerfile) is the opposite architecture: a finite-state transducer
compiled directly from a ~27k-lemma hand-curated dictionary
(apertium-eng-spa.spa.dix) plus explicit inflection paradigms. It can only
ever emit a lemma that is a literal dictionary headword -- there's no way
for it to invent "dijistar", because that string doesn't exist as a node in
the transducer -- and its paradigms correctly encode Spanish's irregular
verb morphology and clitic-splitting rules, which is exactly what the
statistical model fails to generalize. Its downside is coverage: it won't
recognize proper nouns, slang, or anything outside its dictionary, and
(without the tagger disambiguation stage this module doesn't run) it
doesn't use sentence context to pick between multiple valid readings --
it just takes the first, which is usually but not always the most likely
one (see _first_reading_lemma).

Division of labor: spaCy remains the source of truth for POS/morphology
(tense/mood/person/number) and for lemmatizing anything Apertium's
dictionary doesn't cover -- this module only overrides the *lemma* field,
and only for tokens matching is_correction_candidate: verbs/auxiliaries
(where the irregular-conjugation edit-tree failures concentrate), any
lemma already showing the space-separated clitic-artifact signature, or a
noun/adjective/proper-noun whose lemma looks like the edit-tree naively
stripped a trailing "-s" as a plural marker -- which is wrong for the
sizeable set of Spanish nouns that are invariant between singular and
plural because they already end in -s ("dios"->"dio", "lunes"->"lune",
"crisis"->"crisi" are all real spaCy outputs, none of them real words).
"""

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


def _first_reading_lemma(readings: str) -> str | None:
    """Extracts the lemma from Apertium's first (unranked) reading for one
    surface form, or None if Apertium's dictionary doesn't recognize it
    (marked with a leading '*' in lt-proc's output). Compound analyses
    (clitic-attached forms, prepositional contractions) join morphemes with
    '+' -- e.g. "hacer<vblex><inf>+lo<prn>..." for "hacerlo" -- only the
    first morpheme (the verb itself) is kept; the clitic's own lemma isn't
    something we want folded into the verb's lemma."""
    first_reading = readings.split("/", 1)[0]
    if first_reading.startswith("*"):
        return None
    first_morpheme = first_reading.split("+", 1)[0]
    m = _LEMMA_RE.match(first_morpheme)
    return m.group(1).lower() if m else None


def analyze_lemmas(surfaces: list[str]) -> list[str | None]:
    """Batched Apertium morphological analysis -- one lt-proc subprocess
    call for every surface form (order preserved), each entry either the
    dictionary-grounded lemma or None if unrecognized.

    Only word-like surfaces are sent (see _WORDLIKE_RE); anything else would
    risk an Apertium stream syntax error, which fails the entire batch rather
    than the one offending entry -- a single "US$" or "buen@" would otherwise
    take every other surface down with it. Those come back None, which is the
    same answer the caller already handles for a word the dictionary doesn't
    know, and it keeps its spaCy lemma."""
    if not surfaces:
        return []

    sendable = [i for i, s in enumerate(surfaces) if _WORDLIKE_RE.match(s)]
    if not sendable:
        return [None] * len(surfaces)

    result = subprocess.run(
        ["lt-proc", AUTOMORF_BIN],
        input="\n".join(surfaces[i] for i in sendable) + "\n",
        capture_output=True,
        text=True,
        check=True,
    )

    analyzed: list[str | None] = []
    for line in result.stdout.splitlines():
        m = _ANALYSIS_LINE_RE.match(line)
        analyzed.append(_first_reading_lemma(m.group(2)) if m else None)

    lemmas: list[str | None] = [None] * len(surfaces)
    for idx, lemma in zip(sendable, analyzed):
        lemmas[idx] = lemma
    return lemmas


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


def correct_lemmas(surfaces: list[str], pos_tags: list[str], spacy_lemmas: list[str]) -> list[str]:
    """Returns corrected lemmas, same order/length as the inputs. Only
    tokens matching is_correction_candidate are sent to Apertium; every
    other token's spaCy lemma passes through unchanged."""
    candidate_idx = [
        i
        for i in range(len(surfaces))
        if is_correction_candidate(pos_tags[i], surfaces[i], spacy_lemmas[i])
    ]
    apertium_lemmas = analyze_lemmas([surfaces[i] for i in candidate_idx])

    lemmas = list(spacy_lemmas)
    for idx, apertium_lemma in zip(candidate_idx, apertium_lemmas):
        if apertium_lemma is not None:
            lemmas[idx] = apertium_lemma
        elif " " in lemmas[idx]:
            lemmas[idx] = strip_clitic_artifact(lemmas[idx])
    return lemmas
