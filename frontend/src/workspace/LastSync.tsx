import { TriangleAlert } from "lucide-react";
import { useRouter } from "@tanstack/react-router";
import { Button } from "@/components/ui/button.tsx";
import type { ServerStatus } from "../api/index.ts";
import { dismissKey, notifyError } from "../state/notifications.ts";

// An instant uses the viewer's time zone, not the server's UTC display.
const syncTimeFormat = new Intl.DateTimeFormat(undefined, {
	month: "short",
	day: "numeric",
	hour: "numeric",
	minute: "2-digit",
});

/**
 * The server schedules syncs every six hours with a random sub-hour
 * offset, so a healthy install can go one interval plus maximum jitter
 * between successes. `/v1/status` publishes that due-by instant as
 * `nextSyncAt`; stale means the due-by instant has passed. When a status
 * payload carries no `nextSyncAt`, fall back to the same bound computed
 * from the last success so an older server never false-positives either.
 */
export const SYNC_INTERVAL_MS = 6 * 60 * 60 * 1000;
export const SYNC_MAX_JITTER_MS = 60 * 60 * 1000;
export const SYNC_STALE_AFTER_MS = SYNC_INTERVAL_MS + SYNC_MAX_JITTER_MS;

export function isSyncStale(
	lastSyncAt: string,
	now = Date.now(),
	nextSyncAt?: string,
): boolean {
	if (nextSyncAt) {
		const dueBy = new Date(nextSyncAt).getTime();
		if (!Number.isNaN(dueBy)) return now > dueBy;
	}
	const time = new Date(lastSyncAt).getTime();
	return !Number.isNaN(time) && now - time > SYNC_STALE_AFTER_MS;
}

function staleSyncMessage(): string {
	return "Bank sync is stale.";
}

/** Display server-reported freshness without knowledge of its sync provider. */
export function LastSync({
	status,
	now,
}: {
	status: ServerStatus | null;
	now?: number;
}) {
	const router = useRouter();
	// Freshness is wall-clock age against a fixed server instant: it flips
	// fresh→stale exactly once, so reading the clock here cannot oscillate.
	// oxlint-disable-next-line react/purity
	const effectiveNow = now ?? Date.now();
	if (status?.lastSyncAt) {
		const time = new Date(status.lastSyncAt);
		if (Number.isNaN(time.getTime())) return <span>Sync time unavailable</span>;
		const label = <>Last synced {syncTimeFormat.format(time)}</>;
		if (
			status.syncConfigured &&
			isSyncStale(status.lastSyncAt, effectiveNow, status.nextSyncAt)
		) {
			return (
				<Button
					variant="link"
					size="sm"
					onClick={() =>
						notifyError("sync-stale", staleSyncMessage(), {
							label: "Open bank sync",
							onAction: async () => {
								await router.navigate({ to: "/sources" });
								dismissKey("sync-stale");
							},
							pendingLabel: "Opening…",
						})
					}
					className="whitespace-nowrap"
				>
					<TriangleAlert
						size={16}
						strokeWidth={2.5}
						aria-hidden="true"
						className="text-warning-text"
					/>
					<time dateTime={status.lastSyncAt}>{label}</time>
					<span className="sr-only">Sync stale</span>
				</Button>
			);
		}
		return <time dateTime={status.lastSyncAt}>{label}</time>;
	}
	if (status?.syncConfigured === false) return <span>Sync not configured</span>;
	if (status?.syncConfigured === true) return <span>Never synced</span>;
	return <span>Sync status unavailable</span>;
}
