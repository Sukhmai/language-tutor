#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 2 || $# -gt 3 ]]; then
  echo "usage: scripts/load_reference.sh <source-language> <target-language> [artifact-dir]" >&2
  exit 2
fi

source_language=$1
target_language=$2
artifact_dir=${3:-../data}
if [[ ! $source_language =~ ^[a-z]{2,3}$ || ! $target_language =~ ^[a-z]{2,3}$ ]]; then
  echo "language codes must be lowercase ISO-style codes" >&2
  exit 2
fi

backend_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$backend_dir"

frequency_file="${artifact_dir}/${source_language}_lemma_freq.csv"
lexeme_file="${artifact_dir}/${source_language}_lexeme_freq.csv"
if [[ $source_language == es && $target_language == en ]]; then
  sense_file="${artifact_dir}/es_lemma_senses.csv"
else
  sense_file="${artifact_dir}/${source_language}_${target_language}_lemma_senses.csv"
fi

for artifact in "$frequency_file" "$lexeme_file" "$sense_file"; do
  if [[ ! -s $artifact ]]; then
    echo "missing or empty artifact: $artifact" >&2
    exit 1
  fi
done

: "${DATABASE_URL:?DATABASE_URL must be set}"

"${PYTHON:-python3}" scripts/validate_reference.py "$source_language" "$target_language" "$artifact_dir"

go run ./db/seed/load_frequencies.go -language "$source_language" -file "$frequency_file"
go run ./db/seed/load_lexeme_frequencies -language "$source_language" -file "$lexeme_file"
go run ./db/seed/load_senses -language "$source_language" -target-language "$target_language" -file "$sense_file"

# The probe population is built after the senses (analyzer/scripts/
# build_probe_lexicon.py, then build_pseudoword_dict.py), so it is loaded only
# when both artifacts exist. Without them the Yes/No probe for this language
# fails with "no probe lexemes available".
probe_file="${artifact_dir}/${source_language}_probe_lexemes.csv"
pseudoword_file="${artifact_dir}/${source_language}_lemma_pseudowords.csv"
if [[ -s $probe_file && -s $pseudoword_file ]]; then
  go run ./db/seed/load_probe_lexemes -language "$source_language" -file "$probe_file"
  go run ./db/seed/load_pseudowords -language "$source_language" -file "$pseudoword_file"
else
  echo "note: no probe artifacts in ${artifact_dir}; skipped probe load" >&2
fi
