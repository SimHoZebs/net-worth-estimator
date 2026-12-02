# Provisional posting retirement (one-time operator tool)

Drops the retired `transaction_provisional_postings(user_id, transaction_id)`
satellite. Every claimed bank row that still carries a fabricated provisional
posted instant returns to pending with that instant cleared; claims, amounts,
and enablement are preserved.

Neither `setupdb` nor the server calls this tool. `deploy/migrate.sh` invokes it
on the verified candidate copy after the claimed posted-time repair and before
current-schema validation. The original database is not mutated unless the
whole candidate passes verification and is published.

```sh
CGO_ENABLED=0 go -C backend run ./scripts/one-time/retire-provisional-postings --db /absolute/path/app.db
```

Run a standalone invocation only with every API writer stopped and against the
same verified-backup procedure used by the deployment migration body.
`--dry-run` reports the re-pendable row count without writing.

## Retirement candidates and ambiguity

The tool re-pends (`pending = 1`, `posted_time = 0`) every claimed bank row that
is either listed in the satellite or proven legacy-provisional by persisted
source facts. The lifecycle and equality conditions from the retired backfill
are unchanged: only rows with all of these qualify:

- `source NOT IN ('user', 'model', '')`
- `pending = 0` and `void = 0`
- `posted_time > 0`
- `posted_time = transaction_time`

A satellite-listed row must describe a claimed bank occurrence with that shape;
anything else fails closed before any rewrite. A facts-proven candidate
additionally requires `transaction_source_facts` to exist with a facts row
containing a valid JSON object with both:

- `pending` exactly boolean `true`
- a present numeric `postedTime` exactly equal to zero

Both signals are required because a pending feed item can carry a positive
posted timestamp and a settled item can carry zero. Numeric zero alone is not
proof of pending origin.

Every candidate lacking either signal remains unknown and unchanged. This
includes `pending: false`, an absent or null `pending`, a non-boolean `pending`,
and `pending: true` with a positive posted time. Missing facts, a source
without `transaction_source_facts`, and non-object documents are also unknown.
Data safety wins over guessing: an unknown row keeps its owner-edited values and
participation.

Malformed JSON on an equality candidate fails the whole retirement closed
before publication. Malformed facts on non-candidates are outside this tool's
contract. Amounts, claims, and `transaction_sim.enabled` are never rewritten;
only `pending` and `posted_time` move.

Future SimpleFIN facts persist `pending` from `Transaction.IsPending()`. The
tool is idempotent: a retired database reports zero rows and leaves every row
unchanged.
