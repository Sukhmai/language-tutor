FROM python:3.12-slim

WORKDIR /app

# lttoolbox + apertium-eng-spa provide a dictionary-grounded Spanish
# morphological analyzer (lt-proc against the precompiled
# spa-eng.automorf.bin) used by lemma_correction.py to fix known spaCy
# lemmatizer failures -- irregular verb conjugations and clitic-attached
# infinitives that its statistical edit-tree lemmatizer generalizes
# incorrectly even with full sentence context (e.g. "hacerlo" -> "hacer
# él", "dijiste" -> "dijistir"). See lemma_correction.py for the full
# rationale.
RUN apt-get update && apt-get install -y --no-install-recommends \
	lttoolbox apertium-eng-spa \
	libsndfile1 \
	&& rm -rf /var/lib/apt/lists/*

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
RUN python -m spacy download es_core_news_md
# Bake the embedding model into the image so a container start never depends
# on a HuggingFace download (server.py loads it at import time; a cold pull
# on a fresh droplet would otherwise delay or fail startup).
RUN python -c "from sentence_transformers import SentenceTransformer; SentenceTransformer('intfloat/multilingual-e5-small')"

COPY . .

EXPOSE 50051
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "50051"]
