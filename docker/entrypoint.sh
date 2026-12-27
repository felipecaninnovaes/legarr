#!/bin/sh
# Container entrypoint: runs legarr as PUID:PGID (default 1000:1000) after
# handing $LEGARR_CONFIG_DIR to that user. Media is never touched.
# Decisions: docs/adr/0006-docker-image-distribution.md
set -eu

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"

for var in PUID PGID; do
	eval "value=\$$var"
	case "$value" in
	*[!0-9]*)
		echo "legarr: $var must be a non-negative integer, got \"$value\"" >&2
		exit 64
		;;
	esac
done

# Started without root (docker run --user): nothing to adjust.
if [ "$(id -u)" != 0 ]; then
	exec legarr "$@"
fi

# Only so ps and ls show the name; su-exec gets the numeric IDs.
sed -i -E "s/^legarr:([^:]*):[0-9]+:[0-9]+:/legarr:\1:$PUID:$PGID:/" /etc/passwd
sed -i -E "s/^legarr:([^:]*):[0-9]+:/legarr:\1:$PGID:/" /etc/group

mkdir -p "$LEGARR_CONFIG_DIR"
chown -R "$PUID:$PGID" "$LEGARR_CONFIG_DIR"

exec su-exec "$PUID:$PGID" legarr "$@"
