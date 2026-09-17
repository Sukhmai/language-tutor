#!/usr/bin/env bash
set -Eeuo pipefail

readonly BASE_SHA="${1:-}"
readonly HEAD_SHA="${2:-HEAD}"
readonly MIGRATION_DIR="backend/db/migrations"

if [[ -z "$BASE_SHA" ]]; then
	echo "usage: $0 <base-sha> [head-sha]" >&2
	exit 2
fi

while IFS= read -r change; do
	[[ -n "$change" ]] || continue
	status="${change%%$'\t'*}"
	if [[ "$status" != "A" ]]; then
		echo "applied migration history is immutable; only new files are allowed: $change" >&2
		exit 1
	fi
done < <(git diff --name-status --find-renames "$BASE_SHA" "$HEAD_SHA" -- "$MIGRATION_DIR")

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
