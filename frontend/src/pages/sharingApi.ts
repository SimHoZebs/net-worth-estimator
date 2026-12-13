import type {
	CardTotalShare as GeneratedCardTotalShare,
	ExclusionOutputBody as GeneratedExclusionOutput,
	PolicyInput as GeneratedPolicyInput,
	SharedCardTotal as GeneratedSharedCardTotal,
	SharingGrant as GeneratedSharingGrant,
	SharingPolicy as GeneratedSharingPolicy,
	SharingPolicyPreview as GeneratedSharingPolicyPreview,
} from "@/api/generated/model/index.ts";
import { ApiError } from "@/api/http.ts";
import { waypointFetch } from "@/api/waypoint-fetch.ts";

export type SharingAudienceType = GeneratedSharingGrant["audienceType"];
export type SharingIntent = GeneratedSharingGrant["intent"];

/** Generated nullable arrays become non-null lists in the client view. */
export type SharingPolicy = Omit<GeneratedSharingPolicy, "accountIds"> & {
	accountIds: string[];
};
export type SharingPolicyInput = Omit<GeneratedPolicyInput, "accountIds"> & {
	accountIds: string[];
};

/** Counts-only exposure preview; never amounts, payees, or row IDs. */
export type SharingPolicyPreview = Omit<
	GeneratedSharingPolicyPreview,
	"accountIds"
> & { accountIds: string[] };

export type SharingGrant = GeneratedSharingGrant;

/** One owner's consent to share a credit card's total only (never rows). */
export type CardTotalShare = GeneratedCardTotalShare;

/** Recipient-facing aggregate for one card-total share; never line items. */
export type SharedCardTotal = GeneratedSharedCardTotal;

interface PolicyResponse {
	data: { policy: SharingPolicy };
}

interface PreviewResponse {
	data: { preview: SharingPolicyPreview };
}

interface GrantsResponse {
	data: { grants: SharingGrant[] };
}

interface ExclusionResponse {
	data: GeneratedExclusionOutput;
}

interface GrantResponse {
	data: { grant: SharingGrant };
}

interface CardTotalSharesResponse {
	data: { shares: CardTotalShare[] };
}

interface CardTotalShareResponse {
	data: { share: CardTotalShare };
}

interface SharedCardTotalsResponse {
	data: { totals: SharedCardTotal[] };
}

/**
 * One idempotency key per user-initiated share mutation. The caller mints
 * the key when the user acts and reuses that same key for every attempt of
 * that action; a new user action mints a new key. The audit port returns
 * the recorded outcome for a repeated key and rejects key-less mutations.
 */
export function mintShareRequestId(): string {
	return crypto.randomUUID();
}

function policyPath(groupId: string): string {
	return `/v1/shared/policies/${encodeURIComponent(groupId)}`;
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
		const response = await waypointFetch<PolicyResponse>(policyPath(groupId), {
			signal,
		});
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
	const response = await waypointFetch<PolicyResponse>(policyPath(groupId), {
		method: "PUT",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({
			enabled: input.enabled,
			accountIds: input.accountIds,
			startDate: input.startDate ?? "",
			...(input.endDate ? { endDate: input.endDate } : {}),
		}),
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
	const response = await waypointFetch<PreviewResponse>(
		`${policyPath(groupId)}/preview`,
		{
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({
				accountIds: input.accountIds,
				startDate: input.startDate ?? "",
				...(input.endDate ? { endDate: input.endDate } : {}),
			}),
			signal,
		},
	);
	return response.data.preview;
}

/** The owner's explicit per-transaction grants and exclusions. */
export async function listSharingGrants(
	signal?: AbortSignal,
): Promise<SharingGrant[]> {
	const response = await waypointFetch<GrantsResponse>("/v1/shared/grants", {
		signal,
	});
	return response.data.grants ?? [];
}

export async function grantSharedTransaction(
	transactionId: string,
	audienceType: "group",
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<SharingGrant> {
	const response = await waypointFetch<GrantResponse>("/v1/shared/grants", {
		method: "POST",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({
			transactionId,
			audienceType,
			audienceId,
			requestId,
		}),
	});
	return response.data.grant;
}

export async function revokeSharedTransaction(
	transactionId: string,
	audienceType: string,
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<void> {
	await waypointFetch("/v1/shared/grants", {
		method: "DELETE",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({
			transactionId,
			audienceType,
			audienceId,
			requestId,
		}),
	});
}

export async function excludeSharedTransaction(
	transactionId: string,
	audienceType: "group" | "all",
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<SharingGrant> {
	const response = await waypointFetch<ExclusionResponse>(
		"/v1/shared/exclusions",
		{
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({
				transactionId,
				audienceType,
				audienceId,
				requestId,
			}),
		},
	);
	return response.data.exclusion;
}

export async function removeSharedExclusion(
	transactionId: string,
	audienceType: string,
	audienceId: string,
	requestId: string = mintShareRequestId(),
): Promise<void> {
	await waypointFetch("/v1/shared/exclusions", {
		method: "DELETE",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({
			transactionId,
			audienceType,
			audienceId,
			requestId,
		}),
	});
}

function cardTotalSharesPath(groupId: string): string {
	return `/v1/groups/${encodeURIComponent(groupId)}/card-total-shares`;
}

/** The caller's card-total shares for one group, revoked rows included. */
export async function listCardTotalShares(
	groupId: string,
	signal?: AbortSignal,
): Promise<CardTotalShare[]> {
	const response = await waypointFetch<CardTotalSharesResponse>(
		cardTotalSharesPath(groupId),
		{ signal },
	);
	return response.data.shares ?? [];
}

/** Share one credit card's total spent (only) with the group's members. */
export async function createCardTotalShare(
	groupId: string,
	accountId: string,
): Promise<CardTotalShare> {
	const response = await waypointFetch<CardTotalShareResponse>(
		cardTotalSharesPath(groupId),
		{
			method: "POST",
			headers: { "Content-Type": "application/json" },
			body: JSON.stringify({ accountId }),
		},
	);
	return response.data.share;
}

/** Revoke one card-total share; the row stays as an audit record. */
export async function revokeCardTotalShare(
	groupId: string,
	shareId: string,
): Promise<void> {
	await waypointFetch(
		`${cardTotalSharesPath(groupId)}/${encodeURIComponent(shareId)}`,
		{ method: "DELETE" },
	);
}

/** Aggregates shared with the caller; never transaction rows. */
export async function listSharedCardTotals(
	signal?: AbortSignal,
): Promise<SharedCardTotal[]> {
	const response = await waypointFetch<SharedCardTotalsResponse>(
		"/v1/shared/card-totals",
		{ signal },
	);
	return response.data.totals ?? [];
}
