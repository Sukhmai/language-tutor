FROM python:3.12-slim

WORKDIR /app

COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
RUN python -m spacy download es_core_news_md

COPY . .

EXPOSE 50051
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "50051"]
