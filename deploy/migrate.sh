#!/bin/sh
# Generic migration safety frame. Full contract: MIGRATIONS.md.
# The adapter stops API writers and runs this from the target image.
# Never invoke from server startup.
#
# The optional sibling pending-migration.sh (present only while an
# upgrade is pending) takes four commands:
#   check-applied <db>      read-only probe: 0 applied, 1 not, else fail
#   changed-tables          tables it may change, create, or drop
#   convert <candidate-db>  apply the conversion to the candidate only
#   verify <db> <backup-db> read-only postcondition check, must exit 0
# Pending commands run with NET_WORTH_ESTIMATOR_DB unset: they only know
# the paths passed as arguments. With no sibling, exit 0 as a no-op.
set -eu
umask 077
# Resolve this image's setupdb and sqlite3 without overriding a caller that
# deliberately shadows setupdb (for example a rehearsal failure stub).
PATH="$PATH:/app"
export PATH
: "${NET_WORTH_ESTIMATOR_DB:?migrate: NET_WORTH_ESTIMATOR_DB is required}"
db=$NET_WORTH_ESTIMATOR_DB
script_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
pending_script="$script_dir/pending-migration.sh"

fail() { printf 'migrate: %s\n' "$1" >&2; exit 1; }
info() { printf 'migrate: %s\n' "$1"; }
esc() { printf '%s' "$1" | sed "s/'/''/g"; }

# Every pending invocation runs with NET_WORTH_ESTIMATOR_DB unset, so the
# pending script cannot address the live database through the environment;
# it only knows the paths the frame passes as arguments.
run_pending() {
  ( unset NET_WORTH_ESTIMATOR_DB; exec "$pending_script" "$@" )
}

test -f "$db" || fail "Migration requires an existing application database."
case "$db" in *"'"*) fail "Migration requires a database path without single quotes." ;; esac

if [ ! -f "$pending_script" ]; then
  info "no pending migration, nothing to do."
  exit 0
fi

test -x "$pending_script" || fail "Pending migration is present but not executable: $pending_script"
# A hot rollback journal means an interrupted writer: refuse. WAL sidecars
# alone are normal (this storage runs in WAL mode) and the backup API reads
# them consistently, so only the rollback journal gates startup here.
test ! -e "$db-journal" || fail "Database is not quiescent ($db-journal exists): stop every writer and retry."
command -v sqlite3 >/dev/null 2>&1 || fail "sqlite3 is required on PATH."
command -v setupdb >/dev/null 2>&1 || fail "setupdb is required on PATH."

check_integrity() {
  integrity=$(sqlite3 -readonly "$1" 'PRAGMA integrity_check;') || return 1
  test "$integrity" = ok || return 1
  violations=$(sqlite3 -readonly "$1" 'SELECT COUNT(*) FROM pragma_foreign_key_check;') || return 1
  test "$violations" = 0
}

verify_same() {
  table=$1
  changed=$(sqlite3 -readonly "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT count(*) FROM main.\"$table\") != (SELECT count(*) FROM before.\"$table\")
      OR EXISTS(SELECT * FROM main.\"$table\" EXCEPT SELECT * FROM before.\"$table\")
      OR EXISTS(SELECT * FROM before.\"$table\" EXCEPT SELECT * FROM main.\"$table\");") || return 1
  test "$changed" = 0
}

# Already applied: a safe no-op before any backup is taken. The probe is
# read-only by contract; exit 0 is applied, exit 1 is not applied, and
# anything else is ambiguous and fails closed.
set +e
run_pending check-applied "$db" >/dev/null
pending_check_code=$?
set -e
case "$pending_check_code" in
  0)
    info "pending migration already applied, nothing to do."
    exit 0
    ;;
  1) ;;
  *) fail "Pending migration check-applied returned an unexpected exit code ($pending_check_code); refusing to guess. Original unchanged; no backup was taken." ;;
esac

check_integrity "$db" || fail "Application database integrity check failed."

# The declaration contract: every token must be a plain application table
# name. An undeclared change, creation, or drop fails below; a declared
# table is only acceptable when the pending script's own verify passes.
changed_tables_raw=$(run_pending changed-tables) \
  || fail "Pending migration changed-tables failed; refusing to guess. Original unchanged; no backup was taken."
changed_tables=" "
for name in $changed_tables_raw; do
  case "$name" in
    ''|*[!a-z0-9_]*) fail "Pending migration changed-tables declared an invalid table name: $name" ;;
  esac
  changed_tables="$changed_tables$name "
done

is_declared() {
  case "$changed_tables" in
    *" $1 "*) return 0 ;;
    *) return 1 ;;
  esac
}

# Snapshot the original with the SQLite backup API into a new private
# directory on the same volume. The candidate is built from the verified
# snapshot; the original file is untouched until publication.
backup=$(mktemp -d "${db}.analysis-backup.XXXXXX") || fail "Cannot create a private backup directory."
before="$backup/before.db"
sqlite3 -readonly "$db" ".backup '$(esc "$before")'" || fail "Backup copy failed."
# The backup copy inherits WAL mode from the live database. Switch the
# copy itself to rollback-journal mode before hashing it, so every later
# read-only open (integrity, ATTACH in verify_same, digests) stays
# sidecar-free and cannot move the recorded sha256.
sqlite3 "$before" 'PRAGMA journal_mode=DELETE;' >/dev/null || fail "Cannot settle backup journal mode."
check_integrity "$before" || fail "Backup verification failed."
sha=$(sha256sum "$before") || fail "Cannot hash backup."
printf '%s\n' "$sha" > "$backup/sha256sum.txt"
info "Backup ready at $backup ($sha)"
candidate="$backup/candidate.db"
cp "$before" "$candidate" || fail "Cannot stage the migration candidate."

if ! run_pending convert "$candidate" > "$backup/pending-conversion.log" 2>&1; then
  printf 'migrate: pending conversion failed: %s\n' "$(cat "$backup/pending-conversion.log")" >&2
  fail "Pending migration conversion failed. Original unchanged; verified backup retained at $backup. Keep the API stopped."
fi

# Setup validates the complete current schema on the candidate. A digest
# of the logical database also proves that setup itself changed nothing.
validation_before=$(sqlite3 "$candidate" .dump | sha256sum) \
  || fail "Cannot snapshot the candidate. Original unchanged; backup retained at $backup. Keep the API stopped."
if ! setupdb --db "$candidate" > "$backup/setup.log" 2>&1; then
  printf 'migrate: setupdb failed: %s\n' "$(cat "$backup/setup.log")" >&2
  fail "Candidate setup failed. Original unchanged; verified backup retained at $backup. Keep the API stopped."
fi
validation_after=$(sqlite3 "$candidate" .dump | sha256sum) \
  || fail "Cannot snapshot the candidate. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$validation_before" = "$validation_after" \
  || fail "Candidate setup changed schema or rows. Original unchanged; backup retained at $backup."
check_integrity "$candidate" \
  || fail "Candidate integrity check failed. Original unchanged; backup retained at $backup. Keep the API stopped."

# Verify is a read-only postcondition by contract. Digest the candidate
# around it, exactly as setupdb is digested above: a verify that writes
# would otherwise apply its change once on the candidate and again on
# the published database while the frame still reports success.
verify_digest_before=$(sqlite3 "$candidate" .dump | sha256sum) \
  || fail "Cannot digest the candidate before pending verification. Original unchanged; backup retained at $backup. Keep the API stopped."
if ! run_pending verify "$candidate" "$before" > "$backup/pending-verification.log" 2>&1; then
  printf 'migrate: pending postcondition check failed: %s\n' "$(cat "$backup/pending-verification.log")" >&2
  fail "Pending migration postcondition check failed. Original unchanged; verified backup retained at $backup. Keep the API stopped."
fi
verify_digest_after=$(sqlite3 "$candidate" .dump | sha256sum) \
  || fail "Cannot digest the candidate after pending verification. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$verify_digest_before" = "$verify_digest_after" \
  || fail "Pending postcondition check modified the candidate database (verify must be read-only). Original unchanged; verified backup retained at $backup. Keep the API stopped."

# Row preservation: every application table in the backup must be present
# and row-identical in the candidate unless the pending script declared
# it. The pending postcondition above carries the proof for declared
# tables; this loop is the frame's own proof for everything else.
before_tables=$(sqlite3 -readonly "$before" "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name;") \
  || fail "Cannot list backup tables; refusing to publish."
for table in $before_tables; do
  case "$table" in *[!a-z0-9_]*) fail "Unsupported application table name: $table" ;; esac
  if is_declared "$table"; then
    continue
  fi
  present=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = '$table';") \
    || fail "Cannot verify candidate table $table; refusing to publish."
  test "$present" = 1 \
    || fail "Candidate dropped table $table without declaring it in changed-tables. Original unchanged; backup retained at $backup. Keep the API stopped."
  verify_same "$table" \
    || fail "Candidate changed table $table without declaring it in changed-tables. Original unchanged; backup retained at $backup. Keep the API stopped."
done
candidate_tables=$(sqlite3 -readonly "$candidate" "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name;") \
  || fail "Cannot list candidate tables; refusing to publish."
for table in $candidate_tables; do
  case "$table" in *[!a-z0-9_]*) fail "Unsupported application table name: $table" ;; esac
  if is_declared "$table"; then
    continue
  fi
  present_before=$(sqlite3 -readonly "$before" "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = '$table';") \
    || fail "Cannot verify backup table $table; refusing to publish."
  test "$present_before" = 1 \
    || fail "Candidate added table $table without declaring it in changed-tables. Original unchanged; backup retained at $backup. Keep the API stopped."
done

# Immediately before publication, prove two things. The retained backup
# must still hash to the value recorded when it was taken, so nothing the
# conversion or a postcondition did can have altered it. And the live
# database must still logically equal that backup at this
# pre-publication check: a live write present at the check aborts
# publication and survives in the live database.
current_sha=$(sha256sum "$before") || fail "Cannot re-hash backup. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$current_sha" = "$sha" \
  || fail "Backup sha256 mismatch: $before changed after verification. Refusing to publish; original unchanged. Keep the API stopped and investigate $backup before any recovery."
backup_digest=$(sqlite3 -readonly "$before" .dump | sha256sum) \
  || fail "Cannot digest the backup. Original unchanged; backup retained at $backup. Keep the API stopped."
live_digest=$(sqlite3 -readonly "$db" .dump | sha256sum) \
  || fail "Cannot digest the live database. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$backup_digest" = "$live_digest" \
  || fail "Live database differs from the verified backup at the pre-publication check; a live write present at the check aborts publication and remains in $db. Keep the API stopped and reconcile $before with $db before retrying."

# Publish the verified candidate over the original with the backup API.
# The destination file keeps its path, permissions, and ownership.
sqlite3 "$candidate" ".backup main '$(esc "$db")'" \
  || fail "Publication failed. Original may need recovery from the verified backup at $backup. Keep the API stopped."
check_integrity "$db" \
  || fail "Published database failed integrity check. Recover from the verified backup at $backup. Keep the API stopped."
if ! run_pending verify "$db" "$before" > "$backup/pending-verification-published.log" 2>&1; then
  printf 'migrate: pending postcondition check failed on the published database: %s\n' "$(cat "$backup/pending-verification-published.log")" >&2
  fail "Published database failed pending verification. Recover from the verified backup at $backup. Keep the API stopped."
fi
published_digest=$(sqlite3 -readonly "$db" .dump | sha256sum) \
  || fail "Cannot digest the published database. Recover from the verified backup at $backup. Keep the API stopped."
test "$published_digest" = "$verify_digest_before" \
  || fail "Published database failed pending verification: it changed while verify ran (verify must be read-only). Recover from the verified backup at $backup. Keep the API stopped."
current_sha=$(sha256sum "$before") || fail "Cannot re-hash backup after publication. Published database is verified; investigate $backup with the API stopped."
test "$current_sha" = "$sha" \
  || fail "Backup sha256 mismatch after publication: $before changed during published verification. The published database is verified, but the retained backup is not trusted; investigate $backup with the API stopped."

# Publication succeeded: drop the candidate and its sidecars. The
# verified backup, its recorded hash, and the logs are retained; on any
# failure above the candidate stays for operator inspection.
rm -f "$candidate" "$candidate-wal" "$candidate-shm" "$candidate-journal"

info "Applied pending migration. Verified backup retained at $backup."
