import spacy

from gen.analyzer.v1.analyzer_connect import AnalyzerService, AnalyzerServiceASGIApplication
from gen.analyzer.v1.analyzer_pb import AnalyzeRequest, AnalyzeResponse, AnalyzerToken

# Loaded once at process startup so analysis requests never pay model-load
# latency. Spanish only for now; language routing can be added here once
# more languages are supported.
_MODELS = {
    "es": spacy.load("es_core_news_md"),
}


class Analyzer(AnalyzerService):
    async def analyze(self, request: AnalyzeRequest, ctx) -> AnalyzeResponse:
        language = request.language or "es"
        nlp = _MODELS.get(language)
        if nlp is None:
            return AnalyzeResponse(tokens=[])

        doc = nlp(request.text)
        tokens = []
        for tok in doc:
            if tok.is_space:
                continue
            morph = tok.morph.to_dict()
            tokens.append(
                AnalyzerToken(
                    surface=tok.text,
                    lemma=tok.lemma_,
                    pos=tok.pos_,
                    tense=morph.get("Tense", ""),
                    mood=morph.get("Mood", ""),
                    person=morph.get("Person", ""),
                    number=morph.get("Number", ""),
                    start=tok.idx,
                    end=tok.idx + len(tok.text),
                )
            )
        return AnalyzeResponse(tokens=tokens)


app = AnalyzerServiceASGIApplication(Analyzer())
