"""Pointer glosses: dictionary senses that refer to another entry instead of
defining anything -- "past participle of desaparecer", "abbreviation of
por", "alternative form of 3ª", "grafía alternativa de color".

Wiktionary needs these for its own structure, and the reader keeps them: for a
lemma whose only entry is a pointer ("aqui", "x"), the pointer is still the
best hover note there is. They are useless as a quiz answer or a reveal gloss,
though. The reference builders apply two rules everywhere a sense artifact is
written or a quiz pool is built:

1. order_senses: a lexeme's empty pointers ("past participle of perder")
   rank after its other senses, so sense_rank=1 (the default gloss
   everywhere) is a definition whenever one exists. Derivational pointers
   ("diminutive of gato") keep their place; see _HEADS.
2. has_definition: a lemma whose primary lexeme has no quizzable sense -- only
   pointers of either kind, or chat shorthand -- is not quiz material
   (build_probe_lexicon.py drops it from the probe population, which Word
   Storm also draws from).

Before both, resolve_pointers gives a lexeme with no definition its target's
definitions when the pointer names a same-meaning word ("alternative form of
quizá" -> quizás inherits "perhaps").

The phrases are keyed by the *gloss* language (the course's target language),
since that is the language the pointer is written in.
"""

from __future__ import annotations

import re

# Heads of pointer glosses, before their connector ("of", "de", "von", ...).
# Real definitions that happen to start the same way ("a type of", "piece
# of", "the act of") are deliberately absent.
#
# Two kinds, which the rules treat differently:
#   empty    -- carries no meaning of its own: "past participle of perder",
#               "alternative form of soya", "abbreviation of por". Ranked
#               after real senses.
#   derived  -- a transparent derivation: "diminutive of gato", "female
#               equivalent of presidente". Usually the word's main meaning,
#               so it keeps its place (ranking it last promoted "captain's
#               wife" over "female captain"), but it still isn't an answer a
#               learner can type, so it doesn't make a lemma quizzable.
_HEADS: dict[str, dict[str, list[str]]] = {
    "en": {
        "empty": [
            r"(?:past|present) participle",
            r"gerund",
            r"(?:feminine|masculine)(?: singular| plural)",
            r"plural(?: form)?",
            r"(?:superlative|comparative)(?: degree)?(?: form)?",
            r"(?:(?:alternative|alternate|obsolete|archaic|dated|rare|nonstandard|non-standard|"
            r"superseded|informal|uncommon|apocopic|apocopated|elided|syncopic|eye dialect|"
            r"pronunciation|post-1990|pre-1990|euphemistic|common)\s+)+"
            r"(?:form|spelling|letter-case form|typography)",
            r"eye dialect",
            r"misspelling",
            r"ellipsis",
            r"clipping",
            r"abbreviation",
            r"initialism",
            r"acronym",
            r"contraction",
            r"compound",
            r"synonym",
            r"inflection",
            r"apocope",
            r"short(?= for)",
        ],
        "derived": [
            r"(?:female|male|feminine|masculine) equivalent",
            r"(?:feminine|masculine)(?: form)?",
            r"(?:diminutive|augmentative|endearing|pejorative)(?: form)?",
        ],
    },
    "es": {
        "empty": [
            r"(?:grafía|forma|ortografía|escritura)\s+(?:alternativa|obsoleta|anticuada|arcaica|"
            r"antigua|incorrecta|poco usada|desusada|plural)",
            r"variante(?: ortográfica| gráfica)?",
            r"(?:abreviatura|abreviación|sigla|acrónimo|contracción|apócope)",
            r"(?:plural|sinónimo|gerundio|superlativo)",
            r"participio(?: pasado| presente| activo| pasivo)?",
            r"error ortográfico",
        ],
        "derived": [
            r"(?:diminutivo|aumentativo|hipocorístico|femenino)",
            r"forma femenina",
        ],
    },
    "fr": {
        "empty": [
            r"variante(?: orthographique| graphique)?",
            r"(?:graphie|forme|orthographe)\s+(?:alternative|ancienne|rectifiée|archaïque|"
            r"vieillie|plurielle)",
            r"(?:abréviation|sigle|acronyme|contraction|apocope)",
            r"(?:pluriel|synonyme)",
            r"participe (?:passé|présent)",
            r"faute d'orthographe",
        ],
        "derived": [r"(?:diminutif|augmentatif|féminin)", r"forme féminine"],
    },
    "de": {
        "empty": [
            r"(?:kurzform|abkürzung|akronym|kontraktion)",
            r"(?:variante|nebenform|schreibvariante|alternative schreibweise|veraltete schreibweise)",
            r"(?:pluralform|plural|synonym)",
            r"partizip(?: perfekt| präsens| i| ii)?",
        ],
        "derived": [r"(?:diminutiv|verkleinerungsform|femininum)"],
    },
    "it": {
        "empty": [
            r"variante(?: grafica)?",
            r"(?:forma|grafia)\s+(?:alternativa|arcaica|antica|tronca|plurale)",
            r"(?:abbreviazione|sigla|acronimo|contrazione|apocope)",
            r"(?:plurale|sinonimo)",
            r"participio (?:passato|presente)",
        ],
        "derived": [
            r"(?:diminutivo|accrescitivo|vezzeggiativo|femminile)",
            r"forma femminile",
        ],
    },
}

_CONNECTORS = {
    "en": r"(?:of|for)",
    "es": r"(?:de|del)",
    "fr": r"(?:de|d')",
    "de": r"(?:von|des|der|zu)",
    "it": r"(?:dei|degli|delle|della|del|di|d')",
}

# Leading "(qualifier) " and an article ("a diminutive of", "la forme de").
_PREFIX = r"^(?:\([^)]*\)\s*)?(?:(?:a|an|the|un|una|el|la|le|l'|il|lo|die|der|das|eine?)\s+)?"


def _compile(heads: list[str], connector: str) -> re.Pattern[str]:
    return re.compile(
        _PREFIX + r"(?:" + "|".join(heads) + r")\s*" + connector + r"(?:\s+|(?<='))\S", re.I
    )


_POINTER_RE: dict[str, dict[str, re.Pattern[str]]] = {
    language: {kind: _compile(heads, _CONNECTORS[language]) for kind, heads in kinds.items()}
    for language, kinds in _HEADS.items()
}

# Pointers to an inflection of another word. A quoted gloss after one of these
# ("superlative of bueno (“good”)") is the *base* word's meaning, not this
# word's, so it does not make the gloss a definition.
_INFLECTIONAL_RE = re.compile(
    _PREFIX + r"(?:(?:past|present) participle|gerund|plural|inflection|"
    r"(?:feminine|masculine)(?: singular| plural)|"
    r"(?:superlative|comparative)(?: degree)?)\b",
    re.I,
)

# Texting/chat shorthand ("abbreviation of que (“that”) (Internet slang)",
# "mamá (Internet slang, text messaging)"): a real gloss, but not a word to
# quiz anyone on.
_SHORTHAND_RE = re.compile(r"\((?:[^)]*\b)?(?:text messaging|internet slang)\b", re.I)


def _part_kind(part: str, patterns: dict[str, re.Pattern[str]]) -> str | None:
    for kind, pattern in patterns.items():
        match = pattern.match(part)
        if not match:
            continue
        tail = part[match.end():]
        # "female equivalent of novio, girlfriend", "diminutive of palo: small
        # stick", "Kurzform für - Mikrowellenofen": the text after the
        # separator is the definition, so the gloss is real. Qualifier notes
        # ("(text messaging, Internet slang)") don't count.
        if re.search(r",|:\s| [-–] ", re.sub(r"\([^()]*\)", "", tail)):
            return None
        # "ellipsis of bajón de electricidad (“power outage”)": English
        # Wiktionary quotes the target's meaning, which is this word's
        # meaning too -- unless the pointer is to an inflection.
        if "“" in tail and not _INFLECTIONAL_RE.match(part):
            return None
        return kind
    return None


def pointer_kind(gloss: str, gloss_language: str) -> str | None:
    """"empty" or "derived" when every ";"-separated alternative in the gloss
    only points at another entry ("empty" if any alternative is empty), else
    None. "abbreviation of segundo; 2nd" is a real gloss."""
    patterns = _POINTER_RE.get(gloss_language)
    if patterns is None:
        return None
    parts = [p.strip() for p in gloss.split(";") if p.strip()]
    kinds = [_part_kind(p, patterns) for p in parts]
    if not kinds or None in kinds:
        return None
    return "empty" if "empty" in kinds else "derived"


def is_pointer_gloss(gloss: str, gloss_language: str) -> bool:
    """An empty pointer: the gloss defines nothing on its own."""
    return pointer_kind(gloss, gloss_language) == "empty"


def order_senses(glosses: list[str], gloss_language: str) -> list[str]:
    """Empty pointers after everything else, each group in its original
    order. Derived pointers ("diminutive of gato") keep their place."""
    return sorted(glosses, key=lambda g: is_pointer_gloss(g, gloss_language))


def is_quizzable_gloss(gloss: str, gloss_language: str) -> bool:
    """A gloss a learner could be asked to produce or recognise: not a
    pointer of either kind and not chat shorthand."""
    return pointer_kind(gloss, gloss_language) is None and not _SHORTHAND_RE.search(gloss)


def has_definition(glosses: list[str], gloss_language: str) -> bool:
    return any(is_quizzable_gloss(g, gloss_language) for g in glosses)


# Pointers whose target means the same thing as this word, so the target's
# definitions can stand in: "alternative form of quizá" (quizás = perhaps),
# "female equivalent of médico" (médica = doctor), "synonym of cóctel".
# Misspellings, nonstandard/obsolete/pronunciation spellings, diminutives,
# abbreviations and inflections are deliberately not resolved: either the
# target's meaning is wrong for this word, or it isn't a word to teach.
_RESOLVABLE_HEADS = {
    "en": r"(?:(?:alternative|alternate|common|post-1990)\s+)+(?:form|spelling|letter-case form)"
    r"|synonym|(?:female|male|feminine|masculine) equivalent",
    "es": r"grafía alternativa|forma alternativa|variante(?: ortográfica| gráfica)?|sinónimo",
    "fr": r"variante(?: orthographique| graphique)?|(?:graphie|forme|orthographe) alternative|synonyme",
    "de": r"variante|nebenform|schreibvariante|alternative schreibweise|synonym",
    "it": r"variante(?: grafica)?|(?:forma|grafia) alternativa|sinonimo",
}
_RESOLVABLE_RE = {
    language: re.compile(
        _PREFIX + r"(?:" + heads + r")\s*" + _CONNECTORS[language] + r"\s*(?P<target>[^\s(;,“]+)",
        re.I,
    )
    for language, heads in _RESOLVABLE_HEADS.items()
}

# How many of the target's definitions a resolved lexeme inherits.
RESOLVED_SENSES = 3


# Gender equivalents name a word with the same meaning even when the lexeme has
# other senses: "presidenta" is "female equivalent of presidente" and "president's
# wife", and a learner should be able to answer "president".
_GENDER_EQUIVALENT_RE = re.compile(_PREFIX + r"(?:female|male|feminine|masculine) equivalent\b", re.I)


def resolve_pointers(senses: dict[tuple[str, str], list[str]], gloss_language: str) -> int:
    """Gives same-meaning pointers their target's definitions: up to
    RESOLVED_SENSES of the target's quizzable glosses, which are added and
    never replace the lexeme's own senses (the pointer still reads well as a
    note).

    - A lexeme with no quizzable sense ("quizás": "alternative form of
      quizá") gets them first, ahead of the pointer.
    - A gender equivalent ("female equivalent of presidente") gets them in
      the pointer's place, just ahead of it, even when the lexeme has other
      senses.

    The target is looked up with the same POS first, then any POS. Only one
    hop: a target that is itself a pointer contributes nothing. Glosses the
    lexeme already has are not added again, so this is idempotent. Mutates
    senses; returns the number of lexemes changed."""
    pattern = _RESOLVABLE_RE.get(gloss_language)
    if pattern is None:
        return 0
    by_lemma: dict[str, dict[str, list[str]]] = {}
    for (lemma, pos), glosses in senses.items():
        by_lemma.setdefault(lemma.casefold(), {})[pos] = glosses

    def target_definitions(target: str, pos: str) -> list[str]:
        entries = by_lemma.get(target, {})
        candidates = [entries[pos]] if pos in entries else []
        candidates += [g for p, g in sorted(entries.items()) if p != pos]
        for glosses in candidates:
            found = [g for g in glosses if is_quizzable_gloss(g, gloss_language)]
            if found:
                return found[:RESOLVED_SENSES]
        return []

    updates: dict[tuple[str, str], list[str]] = {}
    for (lemma, pos), glosses in senses.items():
        defined = has_definition(glosses, gloss_language)
        result = list(glosses)
        seen = {g.casefold() for g in glosses}
        for gloss in glosses:
            match = pattern.match(gloss)
            if not match:
                continue
            gender = bool(_GENDER_EQUIVALENT_RE.match(gloss))
            if defined and not gender:
                continue
            target = match.group("target").rstrip(".").casefold()
            if target == lemma.casefold():
                continue
            new = [g for g in target_definitions(target, pos) if g.casefold() not in seen]
            if not new:
                continue
            seen.update(g.casefold() for g in new)
            if gender:
                at = result.index(gloss)
                result[at:at] = new
            else:
                result = new + result
                defined = True
        if result != glosses:
            updates[(lemma, pos)] = result
    senses.update(updates)
    return len(updates)
