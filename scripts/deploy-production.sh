#!/usr/bin/env bash
set -Eeuo pipefail

readonly APP_DIR="/opt/amari"
readonly STATE_DIR="/var/lib/amari-deploy"
readonly BACKUP_DIR="/backups/amari-deploy"
readonly COMPOSE_FILE="docker-compose.production.yml"
readonly ENV_FILE=".env.production"
readonly TARGET_SHA="${1:-}"
readonly RUNTIME_SERVICES=(analyzer api worker amari-frontend)
readonly HEALTHY_SERVICES=(db redis analyzer api amari-frontend)

if [[ ! "$TARGET_SHA" =~ ^[0-9a-f]{40}$ ]]; then
	echo "usage: $0 <40-character-lowercase-git-sha>" >&2
	exit 2
fi

mkdir -p "$STATE_DIR" "$BACKUP_DIR"
exec 9>"$STATE_DIR/deploy.lock"
if ! flock -n 9; then
	echo "another amari deployment is already running" >&2
	exit 1
fi

cd "$APP_DIR"

if [[ -n "$(git status --porcelain --untracked-files=no)" ]]; then
	echo "refusing to deploy over tracked changes in $APP_DIR" >&2
	git status --short --untracked-files=no >&2
	exit 1
fi

git fetch --prune origin main
git cat-file -e "$TARGET_SHA^{commit}"
if ! git merge-base --is-ancestor "$TARGET_SHA" origin/main; then
	echo "target $TARGET_SHA is not reachable from origin/main" >&2
	exit 1
fi

had_release_state=false
if [[ -s "$STATE_DIR/current-release" ]]; then
	current_sha="$(<"$STATE_DIR/current-release")"
	had_release_state=true
else
	current_sha="$(git rev-parse HEAD)"
fi

git checkout --detach "$TARGET_SHA"

compose() {
	AMARI_IMAGE_TAG="$1" AMARI_RELEASE_SHA="$2" \
		docker compose --project-directory "$APP_DIR" -f "$3" --env-file "$ENV_FILE" "${@:4}"
}

echo "building release $TARGET_SHA"
compose "$TARGET_SHA" "$TARGET_SHA" "$COMPOSE_FILE" --profile tools build

rollback_tag="rollback-$(date -u +%Y%m%d%H%M%S)"
rollback_ready=true
declare -A image_repositories=(
	[analyzer]="amari/analyzer"
	[api]="amari/api"
	[worker]="amari/worker"
	[amari-frontend]="amari/frontend"
)

for service in "${RUNTIME_SERVICES[@]}"; do
	container_id="$(docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" ps -q "$service")"
	if [[ -z "$container_id" ]]; then
		echo "cannot capture rollback image: $service has no running container" >&2
		rollback_ready=false
		continue
	fi
	image_id="$(docker inspect --format '{{.Image}}' "$container_id")"
	docker image tag "$image_id" "${image_repositories[$service]}:$rollback_tag"
done

rollback_compose="$COMPOSE_FILE"
if [[ -s "$STATE_DIR/current-compose.yml" ]]; then
	rollback_compose="$STATE_DIR/current-compose.yml"
fi

echo "checking migration status"
migration_status="$(compose "$TARGET_SHA" "$TARGET_SHA" "$COMPOSE_FILE" --profile tools run --rm migrate status 2>&1)" || {
	printf '%s\n' "$migration_status" >&2
	exit 1
}
printf '%s\n' "$migration_status"

if grep -qi 'pending' <<<"$migration_status"; then
	backup_name="amari-pre-migrate-$(date -u +%Y%m%dT%H%M%SZ)-${TARGET_SHA:0:12}.sql.gz"
	temporary_backup="$BACKUP_DIR/.$backup_name.tmp"
	echo "pending migrations found; writing $BACKUP_DIR/$backup_name"
	if ! docker exec amari-db pg_dump -U languagetutor languagetutordb | gzip >"$temporary_backup"; then
		rm -f "$temporary_backup"
		echo "database backup failed; migrations were not started" >&2
		exit 1
	fi
	mv "$temporary_backup" "$BACKUP_DIR/$backup_name"
	find "$BACKUP_DIR" -type f -name 'amari-pre-migrate-*.sql.gz' -mtime +14 -delete
fi

echo "applying migrations"
compose "$TARGET_SHA" "$TARGET_SHA" "$COMPOSE_FILE" --profile tools run --rm migrate

show_diagnostics() {
	docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" ps || true
	docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" logs --tail=80 "${RUNTIME_SERVICES[@]}" || true
}

containers_ready() {
	local service container_id health state
	for service in "${HEALTHY_SERVICES[@]}"; do
		container_id="$(docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" ps -q "$service")"
		[[ -n "$container_id" ]] || return 1
		health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}missing{{end}}' "$container_id")"
		[[ "$health" == "healthy" ]] || return 1
	done
	container_id="$(docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" ps -q worker)"
	[[ -n "$container_id" ]] || return 1
	state="$(docker inspect --format '{{.State.Running}} {{.State.Restarting}}' "$container_id")"
	[[ "$state" == "true false" ]]
}

public_release_ready() {
	local expected="$1" body
	body="$(curl --fail --silent --show-error --max-time 8 https://amari.study/healthz)" || return 1
	grep -Fq "\"status\":\"ok\"" <<<"$body" && grep -Fq "\"release\":\"$expected\"" <<<"$body"
}

wait_for_release() {
	local expected="$1"
	for _ in {1..30}; do
		if containers_ready && public_release_ready "$expected"; then
			return 0
		fi
		sleep 10
	done
	return 1
}

rollback() {
	if [[ "$rollback_ready" != true ]]; then
		echo "automatic rollback unavailable because prior images were incomplete" >&2
		return 1
	fi

	echo "restoring application release $current_sha"
	compose "$rollback_tag" "$current_sha" "$rollback_compose" up -d --no-build "${RUNTIME_SERVICES[@]}"

	if [[ "$had_release_state" == true ]]; then
		for _ in {1..18}; do
			if public_release_ready "$current_sha"; then
				echo "application rollback is healthy"
				return 0
			fi
			sleep 10
		done
	else
		# The pre-automation release has no /healthz endpoint. Verify ingress
		# without creating a guest session (HEAD is enough for this first rollback).
		for _ in {1..18}; do
			if curl --fail --silent --show-error --head --max-time 8 https://amari.study >/dev/null; then
				echo "pre-automation application rollback is reachable"
				return 0
			fi
			sleep 10
		done
	fi

	echo "rollback started but did not become healthy" >&2
	return 1
}

echo "starting release $TARGET_SHA"
if ! compose "$TARGET_SHA" "$TARGET_SHA" "$COMPOSE_FILE" up -d --no-build; then
	show_diagnostics
	rollback || true
	exit 1
fi

if ! wait_for_release "$TARGET_SHA"; then
	echo "release $TARGET_SHA failed health verification" >&2
	show_diagnostics
	rollback || true
	exit 1
fi

printf '%s\n' "$TARGET_SHA" >"$STATE_DIR/current-release.tmp"
mv "$STATE_DIR/current-release.tmp" "$STATE_DIR/current-release"
cp "$COMPOSE_FILE" "$STATE_DIR/current-compose.yml.tmp"
mv "$STATE_DIR/current-compose.yml.tmp" "$STATE_DIR/current-compose.yml"

echo "release $TARGET_SHA is healthy"
