#!/bin/sh
# Install the current checkout as /Applications/Orqestra.app for daily use.
#
# The gate (vet, race tests, MyGo vet), the native smoke test, then a
# backup of the data, then the swap. It never quits a
# running Orqestra (agents may be working in it) and never touches the data
# beyond reading it for the backup.
#
#   sh scripts/install-macos.sh            full gate, backup, install
#   sh scripts/install-macos.sh --rollback put the previous build back
set -eu
cd "$(dirname "$0")/.."

# ORQ_APP / ORQ_DATA exist only to test this script on copies.
APP=${ORQ_APP:-/Applications/Orqestra.app}
DATA=${ORQ_DATA:-"$HOME/Library/Application Support/orqestra"}
BACKUPS="$DATA/backups"
KEEP=10

# The previous build is kept outside /Applications: next to the new one,
# Spotlight and Launchpad would list two "Orqestra".
PREV="$DATA/previous-build"
OLD="$PREV/Orqestra.app"
# Any Orqestra counts, wherever its bundle is (a stray copy, the old build).
# Only the executable itself: pgrep -f also matches a shell whose arguments
# merely mention the path.
running() {
	ps -axo comm= | grep -Eq "(^|/)Orqestra\.app[^/]*/Contents/MacOS/Orqestra$"
}

if running; then
	echo "Orqestra is running. Quit it (⌘W, let it finish saving), then try again." >&2
	exit 1
fi

if [ "${1:-}" = "--rollback" ]; then
	[ -d "$OLD" ] || { echo "No $OLD" >&2; exit 1; }
	rm -rf "$PREV/Orqestra.failed.app" && mv "$APP" "$PREV/Orqestra.failed.app" && mv "$OLD" "$APP"
	echo "Rollback: $APP restored; the removed build is in $PREV/Orqestra.failed.app."
	echo "The database is unchanged. If its schema is newer than the old build, the old app refuses to write; restore from $BACKUPS."
	exit 0
fi

if [ -n "$(git status --porcelain)" ]; then
	echo "Working tree is not clean; commit first so the installed build can be traced." >&2
	exit 1
fi
rev=$(git rev-parse --short HEAD)

# A test instance left by an earlier failed smoke holds MyGo's
# single-instance lock (keyed by app name, not HOME) and makes every later
# smoke launch exit at once.
if pgrep -f 'orq(estra)?-e2e' >/dev/null 2>&1; then
	echo "An Orqestra test instance is still running: $(pgrep -f 'orq(estra)?-e2e' | tr '\n' ' ')" >&2
	echo "Stop it (kill <pid>), then try again." >&2
	exit 1
fi

echo "== gate ($rev)"
go vet ./...
go test -race ./...
go tool mygo vet .
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -tags e2e -o "$tmp/orqestra-e2e" .
if ! python3 scripts/native_smoke.py "$tmp/orqestra-e2e" >"$tmp/smoke.log" 2>&1; then
	grep -v IMK "$tmp/smoke.log" >&2
	echo "Native smoke test failed; not installed." >&2
	exit 1
fi
grep '^PASS' "$tmp/smoke.log"
go tool mygo build >/dev/null
built=build/darwin-arm64/Orqestra.app
[ -d "$built" ] || { echo "Build not found at $built" >&2; exit 1; }
codesign -v "$built"

echo "== backup"
if [ -f "$DATA/orqestra.db" ]; then
	dest="$BACKUPS/$(date +%Y%m%d-%H%M%S)-before-$rev"
	mkdir -p "$dest"
	chmod 700 "$BACKUPS" "$dest"
	# sqlite3 .backup takes a consistent copy including the WAL.
	sqlite3 "$DATA/orqestra.db" ".backup '$dest/orqestra.db'"
	for f in settings.json chats.json.imported; do
		if [ -f "$DATA/$f" ]; then cp -p "$DATA/$f" "$dest/"; fi
	done
	chmod 600 "$dest"/*
	echo "$dest"
	# Keep the newest $KEEP backups.
	ls -1d "$BACKUPS"/*/ | sort -r | tail -n +"$((KEEP + 1))" | while read -r old; do rm -rf "$old"; done
else
	echo "no database yet; skipped"
fi

echo "== install"
mkdir -p "$PREV" && chmod 700 "$DATA" "$PREV"
rm -rf "$OLD"
if [ -d "$APP" ]; then mv "$APP" "$OLD"; fi
ditto "$built" "$APP"
codesign -v "$APP"
# A first install has no data folder yet: make it as the app would,
# owner-only, so the revision is recorded.
mkdir -p "$DATA" && chmod 700 "$DATA"
printf '%s\n' "$rev" > "$DATA/installed-revision"
echo "Installed $rev. Previous build: $OLD (rollback: sh scripts/install-macos.sh --rollback)."
