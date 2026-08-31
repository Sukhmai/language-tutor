import spacy
from sentence_transformers import SentenceTransformer

from lemma_correction import correct_annotations
from es_spelling_variants import VARIANTS as ES_SPELLING_VARIANTS
from spelling_variants import normalize_text
from gen.analyzer.v1.analyzer_connect import AnalyzerService, AnalyzerServiceASGIApplication
from gen.analyzer.v1.analyzer_pb import (
    AnalyzeRequest,
    AnalyzeResponse,
    AnalyzerToken,
    EmbedMode,
    EmbedRequest,
    EmbedResponse,
)

# Loaded once at process startup so analysis requests never pay model-load
# latency. Spanish only for now; language routing can be added here once
# more languages are supported.
_MODELS = {
    "es": spacy.load("es_core_news_md"),
}

# These maps are generated from the dictionary-backed sense artifact. They
# run before spaCy so a typo such as "tí" gets the same lemma/POS as "ti",
# while AnalyzerToken.surface continues to reflect the user's original text.
_SPELLING_VARIANTS = {
    "es": ES_SPELLING_VARIANTS,
}

# A single multilingual model covers every language the product supports
# (no per-language embedding model, unlike the spaCy models above) --
# adding a new language later doesn't grow this model's footprint.
_EMBEDDER = SentenceTransformer("intfloat/multilingual-e5-small")

# multilingual-e5 models were trained with a "query: "/"passage: " prefix
# distinguishing which side of retrieval the text is on -- omitting it
# measurably hurts retrieval quality.
_EMBED_PREFIXES = {
    EmbedMode.QUERY: "query: ",
    EmbedMode.DOCUMENT: "passage: ",
}


class Analyzer(AnalyzerService):
    async def analyze(self, request: AnalyzeRequest, ctx) -> AnalyzeResponse:
        language = request.language or "es"
        nlp = _MODELS.get(language)
        if nlp is None:
            return AnalyzeResponse(tokens=[])

        normalized_text = normalize_text(request.text, _SPELLING_VARIANTS.get(language, {}))
        doc = nlp(normalized_text)
        words = [tok for tok in doc if not tok.is_space]

        # Uses Apertium readings to repair invalid lemmas, compounds, and
        # unambiguous POS mistakes while preserving spaCy's contextual choice
        # for ambiguous readings. Batched as one lt-proc call for the whole
        # request rather than per-token.
        lemmas, pos_tags = correct_annotations(
            [tok.text for tok in words],
            [tok.pos_ for tok in words],
            [tok.lemma_ for tok in words],
        )

        tokens = []
        for tok, lemma, pos in zip(words, lemmas, pos_tags):
            morph = tok.morph.to_dict()
            tokens.append(
                AnalyzerToken(
                    # Variant normalization changes only individual word
                    # spellings, never their character length or boundaries.
                    surface=request.text[tok.idx : tok.idx + len(tok.text)],
                    lemma=lemma,
                    pos=pos,
                    tense=morph.get("Tense", ""),
                    mood=morph.get("Mood", ""),
                    person=morph.get("Person", ""),
                    number=morph.get("Number", ""),
                    start=tok.idx,
                    end=tok.idx + len(tok.text),
                )
            )
        return AnalyzeResponse(tokens=tokens)

    async def embed(self, request: EmbedRequest, ctx) -> EmbedResponse:
        prefix = _EMBED_PREFIXES.get(request.mode, "passage: ")
        vector = _EMBEDDER.encode(prefix + request.text, normalize_embeddings=True)
        return EmbedResponse(embedding=vector.tolist())


app = AnalyzerServiceASGIApplication(Analyzer())
