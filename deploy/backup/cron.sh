#!/usr/bin/env bash
# Nightly production backup with incident posting, mirroring
# ~/.local/bin/nwe-watchdog-cron.sh: fetch the current main scripts, run
# them without a model, and on failure post the report into the existing
# OpenCode session as shell output. Install with a nightly crontab line;
# see deploy/northflank/README.md.
#
# The backup scripts and the backend tree used to build the restore-test
# setupdb both come from the fetched origin/main tree extracted into the
# state directory, never from the canonical checkout's working tree,
# which is often stale or dirty. The manifest records the origin/main
# commit the restore test used. The fetch result is captured: a failed
# fetch still runs the backup from the last fetched ref, recording
# fetchOk=false with the ref's commit time and last-fetch time in the
# manifest, unless the last successful fetch was more than 7 days ago,
# in which case the run fails and posts its report. The captured commit
# SHA, never the movable ref, is what gets archived. NWE_BACKUP_CRON_REPO, NWE_BACKUP_CRON_STATE,
# and NWE_BACKUP_CRON_SESSION override the production defaults below;
# they exist so tests can point this wrapper at a fixture repository,
# state directory, and session with fake northflank and opencode binaries
# first on PATH. A caller-supplied NWE_BACKUP_SETUPDB is respected as-is
# (its commit and source come from NWE_BACKUP_SETUPDB_COMMIT and
# NWE_BACKUP_SETUPDB_SOURCE); without one, setupdb is built here.
set -uo pipefail
repo="${NWE_BACKUP_CRON_REPO:-/home/simho/projects/net-worth-estimator}"
state="${NWE_BACKUP_CRON_STATE:-/home/simho/.local/state/nwe-backup}"
session="${NWE_BACKUP_CRON_SESSION:-ses_dc50aa06fffe54yS0w34gWbO2b}"
mkdir -p "$state"
report="$state/report.txt"
srcdir="$state/source"

# The caller's PATH wins so tests can inject fakes; the production
# binary directories are appended for the crontab environment.
export PATH="${PATH:-/usr/bin:/bin}:$HOME/.local/bin:/home/linuxbrew/.linuxbrew/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"

post_report() {
  opencode api post "/api/session/$session/shell" \
    --data "{\"command\":\"cat $report\"}" > /dev/null 2>&1 || true
}

fail_run() {
  printf '%s\n' "backup-production: $1" > "$report"
  post_report
  exit 1
}

# One backup at a time; a still-running previous run keeps its lock.
exec 9>"$state/lock"
if ! flock -n 9; then
  exit 0
fi

# The extracted backend tree is build input only; never leave it behind.
trap 'rm -rf "$state/source/backend"' EXIT

cd "$repo" || fail_run "cannot enter repository $repo"

# FETCH_HEAD's mtime before this attempt is when the last successful
# fetch left the local ref; a failed fetch must not be able to make a
# stale ref look fresh.
gitdir="$(git rev-parse --git-dir 2>/dev/null || true)"
previous_fetch_epoch=""
if [ -n "$gitdir" ] && [ -f "$gitdir/FETCH_HEAD" ]; then
  previous_fetch_epoch="$(stat -c%Y "$gitdir/FETCH_HEAD" 2>/dev/null || true)"
fi

fetch_ok=true
git fetch -q origin main 2>/dev/null || fetch_ok=false
commit="$(git rev-parse origin/main 2>/dev/null)" || fail_run "origin/main is not available in $repo"
commit_time="$(git log -1 --format=%cI "$commit" 2>/dev/null || true)"

last_fetch_epoch="$previous_fetch_epoch"
if [ -n "$gitdir" ] && [ -f "$gitdir/FETCH_HEAD" ]; then
  last_fetch_epoch="$(stat -c%Y "$gitdir/FETCH_HEAD" 2>/dev/null || true)"
  if [ -z "$last_fetch_epoch" ]; then
    last_fetch_epoch="$previous_fetch_epoch"
  fi
fi
last_fetch_time=""
if [ -n "$last_fetch_epoch" ]; then
  last_fetch_time="$(date -u -d "@$last_fetch_epoch" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || true)"
fi

if [ "$fetch_ok" = false ]; then
  now_epoch="$(date +%s)"
  if [ -z "$previous_fetch_epoch" ] || [ $((now_epoch - previous_fetch_epoch)) -gt 604800 ]; then
    fail_run "git fetch origin main failed and the last successful fetch is more than 7 days old (origin/main $commit, commit time ${commit_time:-unknown}, last fetch ${last_fetch_time:-unknown})"
  fi
fi
export NWE_BACKUP_FETCH_OK="$fetch_ok"
export NWE_BACKUP_REF_COMMIT_TIME="$commit_time"
export NWE_BACKUP_REF_LAST_FETCH_TIME="$last_fetch_time"

rm -rf "$srcdir"
mkdir -p "$srcdir"
git archive "$commit" \
  scripts/backup-production.mjs scripts/lib/dev-tmp.mjs scripts/lib/dev-tmp.sh backend \
  | tar -x -C "$srcdir" \
  || fail_run "could not extract origin/main ($commit) into $srcdir"

# shellcheck disable=SC1091 # dev-tmp.sh is extracted from origin/main above
. "$srcdir/scripts/lib/dev-tmp.sh"

if [ -z "${NWE_BACKUP_SETUPDB:-}" ]; then
  if ! go -C "$srcdir/backend" build -o "$state/setupdb" ./cmd/setupdb \
      > "$state/build.log" 2>&1; then
    {
      printf '%s\n' "backup-production: setupdb build from origin/main ($commit) failed"
      cat "$state/build.log"
    } > "$report"
    post_report
    exit 1
  fi
  chmod 700 "$state/setupdb"
  export NWE_BACKUP_SETUPDB="$state/setupdb"
  export NWE_BACKUP_SETUPDB_COMMIT="$commit"
  export NWE_BACKUP_SETUPDB_SOURCE="origin/main"
fi
rm -rf "$srcdir/backend"

# Six-hour expiry bounds the whole run even if a call ignores its timeout.
if timeout --signal=TERM --kill-after=30s 21600 node "$srcdir/scripts/backup-production.mjs" \
    > "$report" 2>&1; then
  exit 0
fi

post_report
exit 1
