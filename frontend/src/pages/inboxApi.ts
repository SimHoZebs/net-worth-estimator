import {
	acceptInboxShare as acceptInboxShareRequest,
	declineInboxShare as declineInboxShareRequest,
	listInbox as listInboxRequest,
} from "@/api/generated/endpoints.ts";
import type {
	InboxShareItem as GeneratedInboxShareItem,
	InboxShareItemStatus as GeneratedInboxStatus,
} from "@/api/generated/model/index.ts";
import type { Transaction } from "@/api/contracts.ts";
import { ownerResource } from "@/auth/resourceScope.ts";

export type InboxStatus = GeneratedInboxStatus;
export type InboxFilter = InboxStatus | "all";

/** Generated item with the client's richer stored transaction preview. */
export type InboxShareItem = Omit<GeneratedInboxShareItem, "transaction"> & {
	transaction?: Transaction;
};

export async function listInbox(
	status: InboxFilter = "pending",
	signal?: AbortSignal,
): Promise<{ items: InboxShareItem[]; pendingCount: number }> {
	const response = await listInboxRequest({ status }, { signal });
	return {
		items: (response.data.items ?? []) as unknown as InboxShareItem[],
		pendingCount: response.data.pendingCount,
	};
}

/** The badge needs one number, not the item list. */
export async function readInboxPendingCount(
	signal?: AbortSignal,
): Promise<number> {
	const response = await listInboxRequest(
		{ status: "all", countOnly: "1" },
		{ signal },
	);
	return response.data.pendingCount;
}

async function mutateShare(
	action: "accept" | "decline",
	ownerUserId: string,
	transactionId: string,
): Promise<InboxShareItem> {
	const body = {
		owner: ownerResource(ownerUserId),
		transactionId,
	};
	const response =
		action === "accept"
			? await acceptInboxShareRequest(body)
			: await declineInboxShareRequest(body);
	return response.data.item as unknown as InboxShareItem;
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
