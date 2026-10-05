#!/usr/bin/env bash
set -Eeuo pipefail

readonly BASE_SHA="${1:-}"
readonly HEAD_SHA="${2:-HEAD}"
readonly MIGRATION_DIR="backend/db/migrations"
readonly SQUASHED_MIGRATION="$MIGRATION_DIR/00002_post_launch.sql"

if [[ -z "$BASE_SHA" ]]; then
	echo "usage: $0 <base-sha> [head-sha]" >&2
	exit 2
fi

# One-time consolidation: only 00001 reached production, so the unpublished
# 00003-00013 files may be replaced by 00002 in the commit that adds it.
squashing=false
if ! git cat-file -e "$BASE_SHA:$SQUASHED_MIGRATION" 2>/dev/null &&
   git cat-file -e "$HEAD_SHA:$SQUASHED_MIGRATION" 2>/dev/null &&
   git diff --quiet "$BASE_SHA" "$HEAD_SHA" -- "$MIGRATION_DIR/00001_init.sql"; then
	squashing=true
fi

tab=$'\t'
squashed_delete_re="^D${tab}"'backend/db/migrations/000(0[3-9]|1[0-3])_[a-z0-9_]+\.sql$'

while IFS= read -r change; do
	[[ -n "$change" ]] || continue
	status="${change%%$'\t'*}"
	if [[ "$status" != "A" ]]; then
		if [[ "$squashing" == true && "$status" == "D" &&
		      "$change" =~ $squashed_delete_re ]]; then
			continue
		fi
		echo "applied migration history is immutable; only new files are allowed: $change" >&2
		exit 1
	fi
done < <(git diff --name-status --no-renames "$BASE_SHA" "$HEAD_SHA" -- "$MIGRATION_DIR")

expected=1
while IFS= read -r migration; do
	filename="${migration##*/}"
	if [[ ! "$filename" =~ ^([0-9]{5})_[a-z0-9_]+\.sql$ ]]; then
		echo "invalid migration filename: $filename" >&2
		exit 1
	fi
	number=$((10#${BASH_REMATCH[1]}))
	if (( number != expected )); then
		printf 'migration %s has number %d; expected %05d\n' "$filename" "$number" "$expected" >&2
		exit 1
	fi
	grep -q '^-- +goose Up$' "$migration" || { echo "$filename is missing -- +goose Up" >&2; exit 1; }
	grep -q '^-- +goose Down$' "$migration" || { echo "$filename is missing -- +goose Down" >&2; exit 1; }
	((expected += 1))
done < <(find "$MIGRATION_DIR" -maxdepth 1 -type f -name '*.sql' -print | sort)
