# Reference data

The frequency and sense tables are populated offline. Runtime analysis uses
Postgres only; it does not fetch dictionaries or read CSV files.

## French, German, and Italian courses

The backend offers `fr`, `de`, and `it` in both directions with English. Build
the artifacts before deploying the API change that advertises these courses.
For the existing production database, follow the
[production rollout runbook](../../../docs/prod-language-rollout-fr-de-it.md)
for backup, tunnel, load order, verification, and deployment.
The analyzer image installs all five spaCy pipelines and loads models on first
use, retaining at most two model objects. Build the new artifacts with the
same models used by the analyzer:

```sh
cd backend
../analyzer/.venv/bin/python scripts/build_multilingual_reference.py
```

The script caches source downloads, supports `--stage frequency|pos|senses`,
and writes the six sense CSVs, three new frequency CSVs, three POS CSVs, and
`multilingual_reference_manifest.json` under `backend/tmp/reference/`.
The English frequency/POS files already in that directory are reused. Build
the source-language probe files after the sense stage:

```sh
cd ..
for language in fr de it; do
  python3 analyzer/scripts/build_probe_lexicon.py \
    --language "$language" --target-language en --artifact-dir backend/tmp/reference
  python3 analyzer/scripts/build_pseudoword_dict.py \
    --language "$language" --artifact-dir backend/tmp/reference
done
```

Run `../analyzer/.venv/bin/python scripts/build_multilingual_reference.py
--stage manifest` from `backend/` after generating the probes to refresh the
artifact checksums. Transfer the manifest with the CSVs; the multi-gigabyte
cached source dumps are only needed to rebuild them.

Each source language has its own `<source>_lemma_freq.csv` and
`<source>_lexeme_freq.csv`, built with the same model used by live analysis.
Each direction has `<source>_<target>_lemma_senses.csv`, for example
`fr_en_lemma_senses.csv` and `en_fr_lemma_senses.csv`. English frequency and
POS data are reused for all English-source pairs. The older English reference
builder produces **Spanish glosses only**; use the multilingual builder for
French, German, and Italian glosses. Review the top-frequency translations,
then validate and load each direction:

```sh
cd backend
for language in fr de it; do
  python3 scripts/validate_reference.py "$language" en tmp/reference
  python3 scripts/validate_reference.py en "$language" tmp/reference
  scripts/load_reference.sh "$language" en tmp/reference
  scripts/load_reference.sh en "$language" tmp/reference
done
```

Load into production **before** deploying the API and worker code that
advertises the courses. The reference loaders are idempotent for frequency
and lexeme data; each sense file is specific to its direction.

Verify nonzero frequency, POS, and dictionary-sense rows with the coverage
query below. Build and load probe lexemes and pseudowords for each new source
language before offering its assessment.
The existing PostHog course-selection, video-submission, processing, word-save,
and review events already carry `language` and `target_language` where
applicable; use those properties to monitor rollout by direction.

The local 2026-10-13 snapshot is packaged as
`backend/tmp/reference/multilingual-reference-2026-10-13.tar.gz`. It contains
the 22 CSVs needed for these courses (including reused English frequency and
probe files), this README, and a manifest with SHA-256 checksums. The archive
and source caches are gitignored. The validator reported this dictionary
coverage among the most frequent source lemmas:

| Direction | Top 100 | Top 1,000 |
| --- | ---: | ---: |
| French → English | 95% | 88.8% |
| German → English | 97% | 87.7% |
| Italian → English | 96% | 87.4% |
| English → French | 99% | 99.2% |
| English → German | 98% | 82.7% |
| English → Italian | 99% | 93.5% |

Uncovered lemmas still go through contextual translation when encountered;
the reference data is not a guarantee that every token has a dictionary gloss.

## Sources and artifacts

| Artifact | Source | Purpose |
| --- | --- | --- |
| `<source>_lemma_freq.csv` | [FrequencyWords](https://github.com/hermitdave/FrequencyWords) word-form counts from OpenSubtitles, lemmatized with the runtime analyzer | Lemma magnitude and rank |
| `<source>_lexeme_freq.csv` | A sample of [OPUS OpenSubtitles](https://opus.nlpl.eu/OpenSubtitles.php), tagged with the runtime analyzer | POS share and lexeme rank |
| `<source>_<target>_lemma_senses.csv` | [Kaikki's Wiktextract exports](https://kaikki.org/) of Wiktionary | Dictionary translations by lemma and POS |
| `<source>_probe_lexemes.csv` | Derived from the frequency and sense artifacts | Dense-ranked lemmas eligible as Yes/No probe items |
| `<source>_lemma_pseudowords.csv` | Generated from the probe lexicon | Non-word catch items for the Yes/No probe |

The established Spanish to English sense artifact is named
`es_lemma_senses.csv`. New language pairs use both codes, for example
`en_es_lemma_senses.csv`. Spanish files live in the repository's `data/`
directory. The English and new multilingual builds use
`backend/tmp/reference/`. Both locations are gitignored. Do not load a CSV
under a different language or target-language code.

The existing Python generators under `analyzer/scripts/` build the Spanish
artifacts. `build_frequency_dict.py` downloads FrequencyWords' Spanish list;
`build_lexeme_freq_dict.py` samples Spanish OPUS subtitles; and
`build_sense_dict.py` streams Kaikki's **English Wiktionary** dump for
Spanish entries and extracts their English glosses.

`backend/scripts/build_english_reference.py` builds the English artifacts.
It uses FrequencyWords' English list, samples English OPUS subtitles, and
streams Kaikki's **Spanish Wiktionary** dump for English entries whose
glosses are in Spanish. Switching the Spanish generator's `lang` filter
would yield English definitions, not Spanish translations.
FrequencyWords is published under its repository license; OPUS asks users
to credit OpenSubtitles for the corpus, and Wiktionary-derived glosses
carry Wiktionary attribution/share-alike terms. Keep those source credits
with any redistributed artifact.

## Build English artifacts

Run from the repository root. The image pins the same English spaCy model
used at runtime. The builder downloads the two large corpora and writes
CSVs, cached source files, and a source manifest under
`backend/tmp/reference/`. Allow about 4 GB of free space for the English
OPUS gzip; interrupted downloads resume from the cached byte offset:

```sh
docker compose build analyzer
docker run --rm -v "$PWD/backend:/repo/backend" -w /repo/backend \
  language-tutor-analyzer python -u scripts/build_english_reference.py
```

The stages can be restarted independently with `--stage frequency`,
`--stage pos`, or `--stage senses`. The sense stage requires both frequency
and POS artifacts. `--sample-stride` controls how many subtitle lines are
tagged; the default samples every 128th line across the whole corpus.
Keep the manifest with the CSVs when transferring them between machines.

The English snapshot built on 2026-09-30 used spaCy `en_core_web_sm` 3.8.0,
sampled 19,471,911 OPUS tokens at stride 128, and produced 35,819 frequency
lemmas, 42,193 POS rows (11 lack a frequency lemma and are skipped at load),
and 22,065 Spanish sense rows. Sense coverage was 100% of the top 100 and
97.2% of the top 1,000 frequency lemmas. The manifest records source URLs,
HTTP ETags, model versions, and artifact checksums so future rebuilds can
be compared to this snapshot.

Review the resulting sense CSV before loading it. Check common words across
parts of speech, especially articles, pronouns, auxiliary verbs, phrasal
verbs, and words with several Spanish glosses. Kaikki's source order is not
a measured sense-frequency ranking. Missing entries should stay missing;
the translator can still generate provisional senses when those words occur.
The review command prints the first 100 lemma ranks and their primary gloss:

```sh
cd backend
python3 scripts/review_reference.py en es tmp/reference 100
```

## Build probe artifacts

The vocabulary probe (`/assessment`) needs a probe lexicon and pseudowords
for the source language. Build them after the senses artifact, from the
repository root (omit the flags for the Spanish defaults in `data/`):

```sh
python3 analyzer/scripts/build_probe_lexicon.py \
  --language en --target-language es --artifact-dir backend/tmp/reference
python3 analyzer/scripts/build_pseudoword_dict.py \
  --language en --artifact-dir backend/tmp/reference
```

Eligibility is "has a dictionary-validated non-proper-noun sense, and the
primary lexeme has a sense that defines it" (see Pointer senses below), so the
English lexicon (8,666 lemmas in the 2026-09-30 snapshot) is bounded by
Spanish-Wiktionary sense coverage, well below the 20,000 `ProbeMaxRank`
ceiling. Growing sense coverage raises the measurable range. Every lexicon
drops digit tokens such as `4th` and dotted abbreviations (`m.`); English and
Spanish also drop stray single letters (Spanish keeps a, e, o, u, y).
Pseudowords are rejected if they are a frequency lemma in the same
language or a common word of the learner's other language. The bands are
log-spaced, so very common bands fall back to a whole-lexicon model.
The download for the exclusion word list needs network access.

## Pointer senses

Wiktionary defines many entries by pointing at another one: "past participle
of desaparecer", "alternative form of quizá", "abbreviation of por",
"female equivalent of médico". Every sense builder applies the rules in
`analyzer/scripts/sense_pointers.py`, keyed by the gloss language:

1. **Resolve.** A lexeme with no definition, whose pointer names a
   same-meaning word (alternative form or spelling, synonym), inherits up to
   three of the target's definitions ahead of the pointer: `quizás` →
   "perhaps, maybe". Gender equivalents always do, even beside other senses:
   `presidenta` → "president, head (leader)". Rows are only ever added, so a
   reload keeps every existing sense id.
2. **Order.** Empty pointers (participles, inflections, variant spellings,
   abbreviations, clippings) rank after a lexeme's real senses, and never make
   a POS the primary when another POS has a real rank-1 sense: `perdido` is
   ADJ "lost", not VERB "past participle of perder". Derivational pointers
   ("diminutive of gato") keep their place.
3. **Exclude.** A lemma whose primary lexeme still has no quizzable sense
   (only pointers, or chat shorthand such as "(Internet slang, text
   messaging)") stays in the reader but is left out of the probe lexicon, and
   so out of Word Storm.

The reader is unaffected beyond the reordering: pointer senses are kept, so
hovering `x` still says "abbreviation of por". Re-ranking the probe lexicon
shifts every dense rank slightly, so reload `probe_lexemes` and
`lemma_pseudowords` together with the senses (`load_reference.sh` does).

## Load order

Run from `backend/` after migrations, with `DATABASE_URL` set. The wrapper
checks that all three artifacts exist before changing the database:

```sh
scripts/load_reference.sh es en
```

For English to Spanish, after building and reviewing the three English
artifacts:

```sh
scripts/load_reference.sh en es tmp/reference
go run ./db/seed/backfill_token_frequencies -language en
```

The wrapper calls the three Go loaders in dependency order, then loads the
probe lexicon and pseudowords (`load_probe_lexemes`, `load_pseudowords`) if
both artifacts are present; without them the language's probe fails with
"no probe lexemes available". Each loader also
accepts `-file` for a targeted refresh or alternate path. The filename must start
with the selected language prefix; sense files for new pairs must include
both language codes. The loaders verify CSV headers and fail on malformed
rows. The lexeme-frequency and sense refreshes run in transactions. Sense
refreshes preserve matching dictionary UUIDs. They park provisional LLM
senses for lexemes now covered by the dictionary, keeping historical sense
references while excluding those provisional senses from future analysis.
When another target already has dictionary senses for a source lemma, the
loader preserves its established primary POS while importing a new target;
loading English-to-French, English-to-German, and English-to-Italian in
sequence therefore does not erase the English-to-Spanish primary choices.
Dictionary senses removed from an artifact are retired, which can clear
historical sense references. Back up live data and review the artifact before
refreshing production.

The wrapper runs `scripts/validate_reference.py` before any database write.
It checks ordering, POS-share totals, sense ranks and primary flags, and
prints coverage among the 100 and 1,000 most frequent lemmas. Rows in the
POS artifact without a frequency lemma are counted and skipped by the
loader; the established Spanish artifact contains some of these.

Token frequency and rank are snapshots written at analysis time. The
frequency-only backfill updates existing analyzed English tokens in batches
after loading the new reference data. It does not rerun analysis or alter
translations. On a live database, load the artifacts first, inspect coverage,
then run the backfill during a quiet period; each batch commits separately.

## Coverage check

Run this query after loading. The target pair should have nonzero rows in
all three categories before enabling frequency-driven English features:

```sql
SELECT 'lemma frequencies' AS category, language AS source_language,
       NULL::text AS target_language, count(*) FROM lemma_frequencies
GROUP BY language
UNION ALL
SELECT 'lexeme frequencies', language, NULL::text, count(*)
FROM lexeme_frequencies GROUP BY language
UNION ALL
SELECT 'dictionary senses', l.language, s.target_language, count(*)
FROM lexeme_senses s JOIN lexemes l ON l.id = s.lexeme_id
WHERE s.source = 'dictionary' AND s.status = 'canonical'
GROUP BY l.language, s.target_language
ORDER BY category, source_language, target_language;
```

Also sample recent `text_tokens` for the new language and compare their
`frequency_rank` and immediate dictionary translation with the artifacts.
For a user-visible rollout, use the existing PostHog `video submitted` →
`video processing completed` funnel broken down by `language` for exposure
and success, `video processing failed` by `stage` for failure, and
`word saved` / `review answered` for meaningful learning outcomes. These
events already carry language and do not require a taxonomy change.

## Adding another language pair

1. Add a runtime analyzer model and make sure its lemma and POS output is
   stable. Regenerate artifacts whenever that model or its correction rules
   change.
2. Choose a word-form count source and a context-bearing corpus for POS
   shares. Use the runtime analyzer to derive both files. Fold `AUX` into
   `VERB`, as the worker does, and keep the existing CSV headers.
3. Choose a Wiktionary edition whose glosses are written in the **target**
   language. Filter to source-language headwords and the frequency lemma
   universe; map its POS labels to the runtime model; remove inflected forms,
   dated senses, and duplicates. Review frequent ambiguous entries and
   record source URLs, dump date, model version, and counts in a manifest.
   If adding a second target for an existing source language, keep the same
   `is_primary_lemma` POS choice across both artifacts: that flag lives on
   source-language lexemes, not target-language senses.
4. Name artifacts `<source>_lemma_freq.csv`, `<source>_lexeme_freq.csv`,
   and `<source>_<target>_lemma_senses.csv`. Run
   `scripts/load_reference.sh <source> <target> <artifact-dir>`, then the
   token-frequency backfill for existing texts.
5. Run the coverage query above and read several real texts in the new pair.
   Reference data alone does not make a course launch-ready: check practice,
   onboarding, narration, and the course gate separately.
