import io
import wave

import numpy as np
import spacy
from sentence_transformers import SentenceTransformer

from lemma_correction import correct_annotations
from es_spelling_variants import VARIANTS as ES_SPELLING_VARIANTS
from spelling_variants import normalize_text
from health import with_health
from gen.analyzer.v1.analyzer_connect import AnalyzerService, AnalyzerServiceASGIApplication
from gen.analyzer.v1.analyzer_pb import (
    AnalyzeRequest,
    AnalyzeResponse,
    AnalyzerToken,
    EmbedMode,
    EmbedRequest,
    EmbedResponse,
    ScoreProsodyRequest,
    ScoreProsodyResponse,
)

try:
    import librosa
except ImportError:  # optional: prosody scoring degrades to unavailable
    librosa = None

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

    async def score_prosody(self, request: ScoreProsodyRequest, ctx) -> ScoreProsodyResponse:
        # Compares the learner's pitch melody against the native speaker's for
        # the *same* words (shadowing), so this is a similarity to one delivery,
        # not conformance to a generic native model. Rhythm/pace are scored on
        # the Go side from word timings; this returns only the intonation match.
        #
        # Best-effort: any failure (missing librosa, an undecodable or silent
        # clip, too few voiced frames) returns 0, which the caller reads as
        # "intonation not scored" rather than an error.
        if librosa is None:
            return ScoreProsodyResponse(intonation_score=0.0)
        try:
            native = _voiced_pitch_track(request.native_audio, request.native_words)
            learner = _voiced_pitch_track(request.learner_audio, request.learner_words)
            if native is None or learner is None:
                return ScoreProsodyResponse(intonation_score=0.0)
            # Resample once onto the shared timeline: the same two arrays back
            # the score and the client's pitch overlay.
            native_contour = _resample_contour(native)
            learner_contour = _resample_contour(learner)
            return ScoreProsodyResponse(
                intonation_score=_contour_similarity(native_contour, learner_contour),
                native_contour=native_contour.tolist(),
                learner_contour=learner_contour.tolist(),
            )
        except Exception:
            return ScoreProsodyResponse(intonation_score=0.0)


# Fixed length of the contours returned to the client. Small enough to send in
# the poll response, dense enough to draw a smooth melody line.
_CONTOUR_POINTS = 128


def _resample_contour(contour, n: int = _CONTOUR_POINTS):
    """A semitone contour resampled onto n points of a normalized [0, 1]
    timeline, so two clips of different length share one x-axis."""
    contour = np.asarray(contour, dtype=float)
    if contour.size == 0:
        return np.zeros(n)
    if contour.size == 1:
        return np.full(n, float(contour[0]))
    return np.interp(np.linspace(0, 1, n), np.linspace(0, 1, contour.size), contour)


def _contour_similarity(a, b) -> float:
    """0..100 from the shape correlation of two already-aligned semitone
    contours. Opposite melodies floor at zero rather than reading as "a little
    bit right"."""
    if np.std(a) == 0 or np.std(b) == 0:
        return 0.0
    corr = float(np.corrcoef(a, b)[0, 1])
    return max(0.0, corr) * 100.0


def _intonation_similarity(native, learner) -> float:
    """Resample both contours onto the shared timeline and score their shape
    correlation. Retained as the unit-tested entry point for the scoring math."""
    return _contour_similarity(_resample_contour(native), _resample_contour(learner))


def _voiced_pitch_track(wav_bytes: bytes, words) -> "np.ndarray | None":
    """Semitone-normalized F0 over just the spoken word spans, or None when
    there is too little voiced audio to read a contour."""
    samples, rate = _decode_wav(wav_bytes)
    if samples.size == 0:
        return None

    f0, _, _ = librosa.pyin(
        samples,
        sr=rate,
        fmin=float(librosa.note_to_hz("C2")),
        fmax=float(librosa.note_to_hz("C6")),
        frame_length=1024,
        hop_length=256,
    )
    hop_sec = 256 / rate

    keep = np.zeros(len(f0), dtype=bool)
    spans = [(w.start_millis, w.end_millis) for w in words] or [(0, int(len(samples) / rate * 1000))]
    for start_ms, end_ms in spans:
        lo = max(0, int(start_ms / 1000 / hop_sec))
        hi = min(len(f0), int(end_ms / 1000 / hop_sec) + 1)
        keep[lo:hi] = True

    voiced = f0[keep & np.isfinite(f0)]
    if voiced.size < 8:
        return None
    ref = float(np.median(voiced))
    if ref <= 0:
        return None
    contour = f0[keep]
    semitones = 12.0 * np.log2(np.where(np.isfinite(contour) & (contour > 0), contour, ref) / ref)
    return semitones


def _decode_wav(wav_bytes: bytes):
    with wave.open(io.BytesIO(wav_bytes), "rb") as wf:
        rate = wf.getframerate()
        channels = wf.getnchannels()
        raw = wf.readframes(wf.getnframes())
    samples = np.frombuffer(raw, dtype=np.int16).astype(np.float32) / 32768.0
    if channels > 1:
        samples = samples.reshape(-1, channels).mean(axis=1)
    return samples, rate


app = with_health(AnalyzerServiceASGIApplication(Analyzer()))
