# ML dataset store (manifest only)

No raw rows are vendored here. This directory holds a registry, not data:
`manifest.json` records sources, row counts, sampling recipes, mapping
pointers, seed hashes, and regeneration commands. Fixtures stay gitignored.

The mitul gated subset stays out of git until its license is confirmed.
Only the deterministic 108,162-row per-resolved-key sample trains the
seed, and only from a local gated parquet that is never committed.

Regenerate the sample from a local gated parquet:

```bash
cd ml && uv run --group eval -- python3 -c "from pathlib import Path; from eval.datasets import load_mitul; print(len(load_mitul(Path('<path/to/transaction-categorization/default/train/0000.parquet>'))))"
```

Expect 108,162 rows: UNIQUE descriptions per resolved leaf/group key,
4,000 per key (the TRANSFER_OUT group has 3), seed 7, keys sorted. The full seed recipe and the
separate, authorized copy to `ml/seed.sqlite3` are owned by the
[evaluation harness README](../README.md#regenerate-the-canonical-seed).

Verify the manifest:

```bash
python3 ml/eval/store/verify.py
```

It checks JSON parses, required keys exist, `ml/seed.sqlite3` sha256
matches the manifest hash, and mapping symbols import from `datasets.py`.
