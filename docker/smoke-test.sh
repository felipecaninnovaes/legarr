#!/usr/bin/env bash
# Smoke test of a built legarr image (spec 0003, R9).
# Usage: docker/smoke-test.sh IMAGE [EXPECTED_VERSION]
set -euo pipefail

image="${1:?usage: $0 IMAGE [EXPECTED_VERSION]}"
expected_version="${2:-}"
prefix="legarr-smoke-$$"
root="$(cd "$(dirname "$0")/.." && pwd)"
containers=()
volumes=()
media=""

compose() {
	LEGARR_SMOKE_IMAGE="$image" LEGARR_SMOKE_MEDIA="$media" \
		docker compose -p "$prefix" --project-directory "$root" \
		-f "$root/docker-compose.example.yml" -f "$root/docker/compose.smoke.yml" "$@"
}

cleanup() {
	for c in "${containers[@]}"; do docker rm -f "$c" >/dev/null 2>&1 || true; done
	for v in "${volumes[@]}"; do docker volume rm -f "$v" >/dev/null 2>&1 || true; done
	if [ -n "$media" ]; then
		compose down -v >/dev/null 2>&1 || true
		rmdir "$media" || true
	fi
}
trap cleanup EXIT

fail() {
	echo "FAIL: $*" >&2
	exit 1
}
pass() { echo "ok: $*"; }

# start NAME [docker run flags...]: runs the image detached with a fresh /config volume.
start() {
	local name="$prefix-$1"
	shift
	containers+=("$name")
	volumes+=("$name-config")
	docker run -d --name "$name" -v "$name-config:/config" "$@" "$image" >/dev/null
}

wait_healthy() {
	local name="$prefix-$1" status=""
	for _ in $(seq 60); do
		status="$(docker inspect -f '{{.State.Health.Status}}' "$name")"
		[ "$status" = healthy ] && return 0
		[ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ] || break
		sleep 1
	done
	docker logs "$name" >&2 || true
	fail "$1: health status is \"$status\", want healthy"
}

# owner NAME PATH: "uid:gid mode" of PATH inside the container.
owner() { docker exec "$prefix-$1" stat -c '%u:%g %a' "$2"; }

# CA4: ffmpeg and ffprobe work inside the image.
docker run --rm --entrypoint ffmpeg "$image" -version >/dev/null || fail "ffmpeg -version"
docker run --rm --entrypoint ffprobe "$image" -version >/dev/null || fail "ffprobe -version"
pass "ffmpeg and ffprobe"

# R5: TZ sets the zone (tzdata is installed).
got="$(docker run --rm -e TZ=America/Sao_Paulo --entrypoint date "$image" +%z)"
[ "$got" = "-0300" ] || fail "TZ=America/Sao_Paulo gave offset $got"
pass "TZ"

# CA5: defaults. Healthy, /api/health answers, config.yaml and
# legarr.db (spec 0004, R1) are 1000:1000 0600.
start defaults
wait_healthy defaults
docker exec "$prefix-defaults" wget -qO- http://127.0.0.1:6868/api/health >/dev/null || fail "GET /api/health"
for file in config.yaml legarr.db; do
	got="$(owner defaults "/config/$file")"
	[ "$got" = "1000:1000 600" ] || fail "defaults: $file is $got, want 1000:1000 600"
done
pass "defaults: healthy, /api/health, config.yaml and legarr.db owner and mode"

# R11: the startup log carries the version.
if [ -n "$expected_version" ]; then
	docker logs "$prefix-defaults" 2>&1 | grep -q "legarr listening .*version=$expected_version\$" ||
		fail "startup log does not show version=$expected_version"
	pass "version $expected_version in the startup log"
fi

# CA8: docker stop ends legarr cleanly (it is PID 1 and gets SIGTERM).
docker stop "$prefix-defaults" >/dev/null
got="$(docker inspect -f '{{.State.ExitCode}}' "$prefix-defaults")"
[ "$got" = 0 ] || fail "docker stop: exit code $got, want 0"
docker logs "$prefix-defaults" 2>&1 | grep -q "legarr stopped" || fail "docker stop: no shutdown log"
pass "clean stop"

# CA6: PUID/PGID other than 1000 on a root-owned /config.
start ids -e PUID=1234 -e PGID=4321
wait_healthy ids
docker exec "$prefix-ids" awk '/^Uid:/ {u=$2} /^Gid:/ {g=$2} END {print u ":" g}' /proc/1/status |
	grep -qx "1234:4321" || fail "PUID/PGID: PID 1 does not run as 1234:4321"
docker exec "$prefix-ids" cat /proc/1/comm | grep -qx legarr || fail "PUID/PGID: PID 1 is not legarr"
for file in config.yaml legarr.db; do
	got="$(owner ids "/config/$file")"
	[ "$got" = "1234:4321 600" ] || fail "PUID/PGID: $file is $got, want 1234:4321 600"
done
pass "PUID/PGID 1234:4321"

# Spec 0005, CA25: reset-auth through docker exec (root) while legarr runs as
# PUID. It applies on the next start, and only once.
# api PATH [JSON]: GET, or POST with a body.
api() {
	docker exec "$prefix-ids" wget -qO- --header 'Content-Type: application/json' ${2:+--post-data "$2"} "http://127.0.0.1:6868$1"
}
want_state() {
	local got
	got="$(api /api/auth/status)" || fail "reset-auth: GET /api/auth/status"
	grep -q "\"state\":\"$1\"" <<<"$got" || fail "reset-auth: state is $got, want $1"
}
account='{"username":"smoke","password":"smoke-test-only"}'
want_state setup
api /api/auth/setup "$account" >/dev/null || fail "reset-auth: create the account"
want_state login
docker exec "$prefix-ids" legarr reset-auth | grep -q "restart" || fail "reset-auth: no hint to restart"
want_state login
docker restart "$prefix-ids" >/dev/null
wait_healthy ids
want_state setup
api /api/auth/setup "$account" >/dev/null || fail "reset-auth: create the account again"
docker restart "$prefix-ids" >/dev/null
wait_healthy ids
want_state login
pass "reset-auth with PUID 1234"

# CA7: invalid PUID/PGID stop the container before legarr starts.
for env in PUID=abc PGID=-1; do
	if out="$(docker run --rm -e "$env" "$image" 2>&1)"; then
		fail "$env: container exited 0"
	fi
	grep -q "${env%%=*} must be a non-negative integer" <<<"$out" || fail "$env: log does not name the variable: $out"
	grep -q "legarr listening" <<<"$out" && fail "$env: legarr started"
done
pass "invalid PUID/PGID"

# CA13: docker-compose.example.yml, with only the media path changed, starts
# legarr, creates config.yaml and makes /data the effective media root.
media="$(mktemp -d)"
containers+=("$prefix-compose")
compose run -d --quiet-pull --name "$prefix-compose" legarr >/dev/null 2>&1 || fail "compose run"
wait_healthy compose
docker exec "$prefix-compose" test -f /config/config.yaml || fail "compose: no config.yaml"
docker logs "$prefix-compose" 2>&1 | grep -q 'translations enabled media_roots=\[/data\]' ||
	fail "compose: effective media_roots is not [/data]"
pass "compose example"

# Uncompressed content; `docker image inspect` also counts compressed blobs.
echo "image size: $(docker run --rm --entrypoint du "$image" -sxm / | cut -f1) MiB"
echo "smoke test passed"
