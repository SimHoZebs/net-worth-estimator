import {
	createCardTotalShare as createCardTotalShareRequest,
	excludeSharedTransaction as excludeSharedTransactionRequest,
	getSharingPolicy as getSharingPolicyRequest,
	grantSharedTransaction as grantSharedTransactionRequest,
	listCardTotalShares as listCardTotalSharesRequest,
	listSharedCardTotals as listSharedCardTotalsRequest,
	listSharingGrants as listSharingGrantsRequest,
	previewSharingPolicy as previewSharingPolicyRequest,
	removeSharedExclusion as removeSharedExclusionRequest,
	revokeCardTotalShare as revokeCardTotalShareRequest,
	revokeSharedTransaction as revokeSharedTransactionRequest,
	setSharingPolicy as setSharingPolicyRequest,
} from "@/api/generated/endpoints.ts";
import type {
	CardTotalShare as GeneratedCardTotalShare,
	GrantInput as GeneratedGrantInput,
	PolicyInput as GeneratedPolicyInput,
	SharedCardTotal as GeneratedSharedCardTotal,
	SharingGrant as GeneratedSharingGrant,
	SharingPolicy as GeneratedSharingPolicy,
	SharingPolicyPreview as GeneratedSharingPolicyPreview,
} from "@/api/generated/model/index.ts";
import { ApiError } from "@/api/http.ts";

export type SharingAudienceType = GeneratedSharingGrant["audienceType"];
export type SharingIntent = GeneratedSharingGrant["intent"];

export type SharingPolicy = GeneratedSharingPolicy;
/** Client input always carries the selected accounts explicitly. */
export type SharingPolicyInput = Omit<GeneratedPolicyInput, "accountIds"> & {
	accountIds: string[];
};

/** Counts-only exposure preview; never amounts, payees, or row IDs. */
export type SharingPolicyPreview = GeneratedSharingPolicyPreview;

export type SharingGrant = GeneratedSharingGrant;

/** One owner's consent to share a credit card's total only (never rows). */
export type CardTotalShare = GeneratedCardTotalShare;

/** Recipient-facing aggregate for one card-total share; never line items. */
export type SharedCardTotal = GeneratedSharedCardTotal;

/**
 * One idempotency key per user-initiated share mutation. The caller mints
 * the key when the user acts and reuses that same key for every attempt of
 * that action; a new user action mints a new key. The audit port returns
 * the recorded outcome for a repeated key and rejects key-less mutations.
 */
export function mintShareRequestId(): string {
	return crypto.randomUUID();
}

/**
 * One member's stored preference for one group. Absent (404) means
 * automatic sharing is off; resolves null so the consent screen renders
 * the off-by-default state instead of an error.
 */
export async function getSharingPolicy(
	groupId: string,
	signal?: AbortSignal,
): Promise<SharingPolicy | null> {
	try {
		const response = await getSharingPolicyRequest(groupId, { signal });
		return response.data.policy;
	} catch (cause) {
		if (cause instanceof ApiError && cause.status === 404) return null;
		throw cause;
	}
}

export async function setSharingPolicy(
	groupId: string,
	input: SharingPolicyInput,
): Promise<SharingPolicy> {
	const response = await setSharingPolicyRequest(groupId, {
		enabled: input.enabled,
		accountIds: input.accountIds,
		startDate: input.startDate ?? "",
		...(input.endDate ? { endDate: input.endDate } : {}),
	});
	return response.data.policy;
}

/**
 * Counts-only preview for unsaved preference values. Persists nothing, so
 * the consent screen can show exposure before enabling. Rejects unknown
 * accounts and invalid intervals with the server message, safe to show.
 */
export async function previewSharingPolicy(
	groupId: string,
	input: Omit<SharingPolicyInput, "enabled">,
	signal?: AbortSignal,
): Promise<SharingPolicyPreview> {
	const response = await previewSharingPolicyRequest(
		groupId,
		{
			accountIds: input.accountIds,
			startDate: input.startDate ?? "",
			...(input.endDate ? { endDate: input.endDate } : {}),
		},
		{ signal },
	);
	return response.data.preview;
}

/** The owner's explicit per-transaction grants and exclusions. */
export async function listSharingGrants(
	signal?: AbortSignal,
): Promise<SharingGrant[]> {
	const response = await listSharingGrantsRequest({ signal });
	return response.data.grants;
}

export async function grantSharedTransaction(
	transactionId: string,
	audienceType: "group",
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<SharingGrant> {
	const response = await grantSharedTransactionRequest({
		transactionId,
		audienceType,
		audienceId,
		requestId,
	});
	return response.data.grant;
}

export async function revokeSharedTransaction(
	transactionId: string,
	audienceType: string,
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<void> {
	await revokeSharedTransactionRequest({
		transactionId,
		audienceType: audienceType as GeneratedGrantInput["audienceType"],
		audienceId,
		requestId,
	});
}

export async function excludeSharedTransaction(
	transactionId: string,
	audienceType: "group" | "all",
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<SharingGrant> {
	const response = await excludeSharedTransactionRequest({
		transactionId,
		audienceType,
		audienceId,
		requestId,
	});
	return response.data.exclusion;
}

export async function removeSharedExclusion(
	transactionId: string,
	audienceType: string,
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<void> {
	await removeSharedExclusionRequest({
		transactionId,
		audienceType: audienceType as GeneratedGrantInput["audienceType"],
		audienceId,
		requestId,
	});
}

/** The caller's card-total shares for one group, revoked rows included. */
export async function listCardTotalShares(
	groupId: string,
	signal?: AbortSignal,
): Promise<CardTotalShare[]> {
	const response = await listCardTotalSharesRequest(groupId, { signal });
	return response.data.shares;
}

/** Share one credit card's total spent (only) with the group's members. */
export async function createCardTotalShare(
	groupId: string,
	accountId: string,
): Promise<CardTotalShare> {
	const response = await createCardTotalShareRequest(groupId, { accountId });
	return response.data.share;
}

/** Revoke one card-total share; the row stays as an audit record. */
export async function revokeCardTotalShare(
	groupId: string,
	shareId: string,
): Promise<void> {
	await revokeCardTotalShareRequest(groupId, shareId);
}

/** Aggregates shared with the caller; never transaction rows. */
export async function listSharedCardTotals(
	signal?: AbortSignal,
): Promise<SharedCardTotal[]> {
	const response = await listSharedCardTotalsRequest({ signal });
	return response.data.totals;
}
