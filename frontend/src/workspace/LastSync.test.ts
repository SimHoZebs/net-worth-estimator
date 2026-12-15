import { describe, expect, test } from "vitest";
import { isSyncStale, SYNC_STALE_AFTER_MS } from "./LastSync.tsx";

const lastSyncAt = "2026-10-18T14:30:00Z";
const lastSync = new Date(lastSyncAt).getTime();
// One scheduler interval plus maximum jitter after the last success.
const nextSyncAt = new Date(lastSync + SYNC_STALE_AFTER_MS).toISOString();

describe("isSyncStale", () => {
	test("a just-synced install at maximum jitter is not stale before its next scheduled run", () => {
		// Six hours and fifty-nine minutes after the last success: past the
		// old hard-coded six-hour threshold, still inside the jittered window.
		const justBeforeDue = lastSync + SYNC_STALE_AFTER_MS - 60_000;
		expect(isSyncStale(lastSyncAt, justBeforeDue, nextSyncAt)).toBe(false);
		expect(
			isSyncStale(
				lastSyncAt,
				lastSync + 6 * 60 * 60 * 1000 + 30 * 60 * 1000,
				nextSyncAt,
			),
		).toBe(false);
	});

	test("stale only once the published due-by instant has passed", () => {
		expect(
			isSyncStale(lastSyncAt, lastSync + SYNC_STALE_AFTER_MS, nextSyncAt),
		).toBe(false);
		expect(
			isSyncStale(lastSyncAt, lastSync + SYNC_STALE_AFTER_MS + 1, nextSyncAt),
		).toBe(true);
	});

	test("without nextSyncAt the fallback bound is interval plus maximum jitter", () => {
		expect(isSyncStale(lastSyncAt, lastSync + 6 * 60 * 60 * 1000)).toBe(false);
		expect(isSyncStale(lastSyncAt, lastSync + SYNC_STALE_AFTER_MS - 1)).toBe(
			false,
		);
		expect(isSyncStale(lastSyncAt, lastSync + SYNC_STALE_AFTER_MS + 1)).toBe(
			true,
		);
	});

	test("unparseable instants are never stale", () => {
		expect(isSyncStale("not-a-date", lastSync, nextSyncAt)).toBe(false);
		expect(isSyncStale(lastSyncAt, lastSync, "not-a-date")).toBe(false);
	});
});
