import {
	copySharedTransaction,
	getGroupFeed,
} from "@/api/generated/endpoints.ts";
import type {
	AmountInputBinding,
	GroupFeedAudience,
	GroupFeedItem,
	GroupFeedOutputBody,
	GroupFeedTotals,
	Transaction as GeneratedTransaction,
} from "@/api/generated/model/index.ts";
import { ownerResource } from "@/auth/resourceScope.ts";
import { mintShareRequestId } from "@/pages/sharingApi.ts";

export type FeedDirection = "in" | "out" | "transfer";

export type FeedAudience = GroupFeedAudience;

export type FeedAmountInput = AmountInputBinding;

export type FeedTransactionAmount = GeneratedTransaction["amount"];

export type FeedTransaction = GeneratedTransaction;

export type FeedItem = GroupFeedItem;

export type FeedTotals = GroupFeedTotals;

export interface FeedFilters {
	startDate?: string;
	endDate?: string;
	members?: string[];
	directions?: FeedDirection[];
	limit?: number;
	cursor?: string;
}

export type FeedPage = GroupFeedOutputBody;

export async function fetchGroupFeed(
	groupId: string,
	filters: FeedFilters = {},
	signal?: AbortSignal,
): Promise<FeedPage> {
	const response = await getGroupFeed(
		groupId,
		{
			startDate: filters.startDate,
			endDate: filters.endDate,
			member: filters.members,
			direction: filters.directions,
			limit: filters.limit?.toString(),
			cursor: filters.cursor,
		},
		{ signal },
	);
	const body = response.data;
	return {
		groupId: body.groupId,
		items: body.items.map((item) => ({
			...item,
			transaction: {
				...item.transaction,
				destinations: item.transaction.destinations ?? [],
			},
		})),
		totals: body.totals,
		page: body.page,
	};
}

export async function saveSharedCopy(
	ownerUserId: string,
	transactionId: string,
	requestId: string = mintShareRequestId(),
): Promise<FeedTransaction> {
	const response = await copySharedTransaction({
		owner: ownerResource(ownerUserId),
		transactionId,
		requestId,
	});
	return response.data.transaction;
}
