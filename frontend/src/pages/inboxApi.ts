import type {
	InboxShareItem as GeneratedInboxShareItem,
	InboxShareItemStatus as GeneratedInboxStatus,
} from "@/api/generated/model/index.ts";
import type { Transaction } from "@/api/contracts.ts";
import { waypointFetch } from "@/api/waypoint-fetch.ts";
import { ownerResource } from "@/auth/resourceScope.ts";

export type InboxStatus = GeneratedInboxStatus;
export type InboxFilter = InboxStatus | "all";

/** Generated item with the client's richer stored transaction preview. */
export type InboxShareItem = Omit<GeneratedInboxShareItem, "transaction"> & {
	transaction?: Transaction;
};

interface InboxListResponse {
	data: { items: InboxShareItem[]; pendingCount: number };
}

interface InboxItemResponse {
	data: { item: InboxShareItem };
}

export async function listInbox(
	status: InboxFilter = "pending",
	signal?: AbortSignal,
): Promise<{ items: InboxShareItem[]; pendingCount: number }> {
	const params = new URLSearchParams({ status });
	const response = await waypointFetch<InboxListResponse>(
		`/v1/inbox?${params.toString()}`,
		{ signal },
	);
	return {
		items: response.data.items ?? [],
		pendingCount: response.data.pendingCount ?? 0,
	};
}

/** The badge needs one number, not the item list. */
export async function readInboxPendingCount(
	signal?: AbortSignal,
): Promise<number> {
	const response = await waypointFetch<{
		data: { pendingCount: number };
	}>("/v1/inbox?status=all&countOnly=1", { signal });
	return response.data.pendingCount ?? 0;
}

async function mutateShare(
	action: "accept" | "decline",
	ownerUserId: string,
	transactionId: string,
): Promise<InboxShareItem> {
	const response = await waypointFetch<InboxItemResponse>(
		`/v1/inbox/shares/${action}`,
		{
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({
				owner: ownerResource(ownerUserId),
				transactionId,
			}),
		},
	);
	return response.data.item;
}

export function acceptInboxShare(
	ownerUserId: string,
	transactionId: string,
): Promise<InboxShareItem> {
	return mutateShare("accept", ownerUserId, transactionId);
}

export function declineInboxShare(
	ownerUserId: string,
	transactionId: string,
): Promise<InboxShareItem> {
	return mutateShare("decline", ownerUserId, transactionId);
}
