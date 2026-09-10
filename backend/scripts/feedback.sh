#!/usr/bin/env bash
set -euo pipefail

if [[ -z "${DATABASE_URL:-}" ]]; then
	printf 'DATABASE_URL is required\n' >&2
	exit 1
fi

where_clause='WHERE f.reviewed_at IS NULL'
case "${1:-}" in
	'') ;;
	--all) where_clause='' ;;
	--mark-reviewed)
		feedback_id="${2:-}"
		if [[ ! "$feedback_id" =~ ^[0-9a-fA-F-]{36}$ ]]; then
			printf 'A feedback UUID is required.\n' >&2
			exit 2
		fi
		psql "$DATABASE_URL" \
			--no-psqlrc \
			--set ON_ERROR_STOP=1 \
			--pset pager=off \
			--command "UPDATE product_feedback SET reviewed_at = NOW() WHERE id = '$feedback_id'::uuid AND reviewed_at IS NULL;"
		exit
		;;
	*)
		printf 'Usage: %s [--all | --mark-reviewed UUID]\n' "$0" >&2
		exit 2
		;;
esac

psql "$DATABASE_URL" \
	--no-psqlrc \
	--set ON_ERROR_STOP=1 \
	--pset pager=off \
	--expanded \
	--command "
SELECT
    f.id,
    f.user_id,
    f.created_at,
    f.category,
    f.language,
    f.source,
    f.route,
    EXISTS (SELECT 1 FROM credentials c WHERE c.user_id = f.user_id) AS has_account,
    f.message,
    f.reviewed_at
FROM product_feedback f
${where_clause}
ORDER BY f.created_at DESC;
"
