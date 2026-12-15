import { queryOptions, useQuery } from "@tanstack/react-query";
import { getUserScope } from "@/auth/resourceScope.ts";
import {
	refreshQueries,
	scopedQueryFn,
	userResourceKey,
} from "@/state/scopedState.ts";
export { userResourceKey } from "@/state/scopedState.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";
import { notifyError } from "@/state/notifications.ts";
import { useUserScope } from "@/state/useUserScope.ts";
import {
	getAmountResolvers,
	getServerStatus as fetchServerStatus,
	listAccountBalances,
	listAmountPresets,
	listCheckpoints,
	listEvaluationSummary,
	listPaymentTerms,
	listPlannedPurchases,
	listSchedules,
	listTransactionCatalog,
	listTransactions,
} from "@/api/generated/endpoints.ts";
import type { AccountBalanceRow } from "@/api/generated/model/accountBalanceRow.ts";
import type { Checkpoint } from "@/api/generated/model/checkpoint.ts";
import type { ListCheckpointsParams } from "@/api/generated/model/listCheckpointsParams.ts";
import type { PaymentTerms } from "@/api/generated/model/paymentTerms.ts";
import type { ScheduleRow } from "@/api/generated/model/scheduleRow.ts";
import type { TransactionRow } from "@/api/generated/model/transactionRow.ts";
import type { AmountPreset as GeneratedAmountPreset } from "@/api/generated/model/amountPreset.ts";
import type { PlannedPurchase as GeneratedPlannedPurchase } from "@/api/generated/model/plannedPurchase.ts";
import { ApiHttpError } from "@/api/http.ts";
import { nextUtcMidnight, todayIso } from "@/domain/format.ts";
import {
	EVALUATION_KINDS,
	type AmountPreset,
	type BackendPlannedPurchase,
	type EvaluationTables,
	type ServerStatus,
} from "@/api/index.ts";
import {
	normalizeAccountBalances,
	normalizeCheckpointList,
	normalizeEvaluationSummary,
	normalizePaymentTermsList,
	normalizePlannedPurchases,
	normalizeScheduleList,
	normalizeTransactionCatalog,
	normalizeTransactionList,
} from "@/api/contracts.ts";

const USER_CHANGED = "The active user changed or the request was canceled.";

const defaults = {
	staleTime: Infinity,
	gcTime: Infinity,
	retry: false as const,
};

export function statusOptions(scope = getUserScope()) {
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("status", scope),
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal) =>
				(await fetchServerStatus({ signal })).data as ServerStatus,
		}),
	});
}

/** Single normalization for a generated preset row into the display shape. */
function normalizePreset(row: GeneratedAmountPreset): AmountPreset {
	return {
		id: row.id,
		name: row.name,
		label: row.label,
		summary: row.summary ?? null,
		whenUse: row.whenUse ?? null,
		amount: row.amount as AmountPreset["amount"],
		enabled: row.enabled,
	};
}

/** Single normalization for a generated planned-purchase row. */
function normalizePurchase(
	row: GeneratedPlannedPurchase,
): BackendPlannedPurchase {
	return {
		id: row.id,
		name: row.name,
		fundingAccountId: row.fundingAccountId ?? null,
		cost: row.cost,
		earliestDate: row.earliestDate,
		enabled: row.enabled,
		priority: row.priority,
		setAsidePerPaycheck: row.setAsidePerPaycheck ?? null,
	};
}

export function presetsOptions(scope = getUserScope()) {
	const fetchPresets = scopedQueryFn({
		scope,
		message: USER_CHANGED,
		fetch: async (signal) => (await listAmountPresets({ signal })).data,
		onError: (error, signal) => {
			if (scope === getUserScope() && !signal.aborted)
				notifyError(
					"amount-presets",
					error instanceof Error
						? error.message
						: "The amount presets could not be loaded.",
				);
		},
	});
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("presets", scope),
		queryFn: async (context) =>
			(await fetchPresets(context)).presets?.map(normalizePreset) ?? [],
	});
}

export function resolversOptions(scope = getUserScope()) {
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("resolvers", scope),
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			assertBefore: true,
			fetch: async (signal) => (await getAmountResolvers({ signal })).data,
		}),
	});
}

export function useAmountResolvers() {
	const scope = useUserScope();
	return useQuery(
		{
			...resolversOptions(scope),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function getServerStatus(scope = getUserScope()) {
	return scope.status === "ready"
		? serverQueryClient().getQueryData<ServerStatus>(
				userResourceKey("status", scope),
			)
		: undefined;
}
// Startup activation: readers observe cache without fetching.
export function useServerStatus(options: { enabled?: boolean } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...statusOptions(scope),
			enabled: options.enabled ?? false,
		},
		serverQueryClient(),
	);
}
export function useAmountPresets(options: { enabled?: boolean } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...presetsOptions(scope),
			enabled: options.enabled ?? false,
		},
		serverQueryClient(),
	);
}

export function workspaceIsBusy() {
	const cache = serverQueryClient();
	return (
		cache.isFetching({ queryKey: userResourceKey("status") }) > 0 ||
		cache.isMutating({
			mutationKey: ["workspace-write", getUserScope().key, "model"],
		}) > 0
	);
}

/**
 * Explicit refreshes retain Query's last good data. A save completes before a
 * refresh starts. `waitForWrites: false` is for a refresh already running
 * inside the guarded write, whose own mutation would otherwise deadlock it.
 * Returns whether the status and projection rows fetched. Only presets
 * and catalog stay best-effort: the projection reads the six rows, so
 * a failed row must leave the stamp unapplied for retry.
 */
export async function reloadWorkspace(
	options: { waitForWrites?: boolean } = {},
): Promise<boolean> {
	const scope = getUserScope();
	const cache = serverQueryClient();
	const mutationKey = ["workspace-write", scope.key, "model"];
	if ((options.waitForWrites ?? true) && cache.isMutating({ mutationKey }))
		await new Promise<void>((resolve) => {
			const stop = cache.getMutationCache().subscribe(() => {
				if (!cache.isMutating({ mutationKey })) {
					stop();
					resolve();
				}
			});
		});
	if (scope !== getUserScope() || scope.status !== "ready") return false;
	const results = await refreshQueries({
		scope,
		invalidate: [["user-resources", scope.key]],
		fetch: [
			statusOptions(scope),
			presetsOptions(scope),
			catalogOptions(scope),
			evalSummaryOptions(scope),
			transactionsOptions(scope),
			schedulesOptions(scope),
			checkpointsOptions(scope),
			purchasesOptions(scope),
			paymentTermsOptions(scope),
		],
		throwOnError: false,
	});
	if (scope !== getUserScope() || scope.status !== "ready") return false;
	// Balance rows decide whether the current account detail stays mounted.
	// Finish the projection reads it observes before publishing a deletion,
	// otherwise unmounting that view cancels their in-flight fetches.
	const [balances] = await refreshQueries({
		scope,
		fetch: [balancesOptions(scope)],
		throwOnError: false,
	});
	const requiredIdx = [0, 3, 4, 5, 6, 7] as const;
	const requiredOk =
		requiredIdx.every((index) => results[index]?.status === "fulfilled") &&
		balances?.status === "fulfilled";
	const statusOk = results[0]?.status === "fulfilled";
	if (scope === getUserScope() && statusOk) {
		// A successful explicit reload resets a temporary permission guard.
		// Each failed row keeps its last good data; callers stay retryable.
		for (const mutation of cache
			.getMutationCache()
			.findAll({ mutationKey, status: "error" }))
			if (
				mutation.state.error instanceof ApiHttpError &&
				mutation.state.error.status === 403
			)
				cache.getMutationCache().remove(mutation);
	}
	return requiredOk && scope === getUserScope();
}

export interface AccountBalances {
	accounts: AccountBalanceRow[];
	asOf: string;
	revision: string | null;
}

export interface TransactionList {
	transactions: TransactionRow[];
	revision: string | null;
}

export interface ScheduleList {
	schedules: ScheduleRow[];
	revision: string | null;
}

export interface PurchaseList {
	plannedPurchases: BackendPlannedPurchase[];
	revision: string | null;
}

export interface TransactionCatalog {
	items: { id: string; kind: string; name: string }[];
	revision: string | null;
}

export interface CheckpointList {
	checkpoints: Checkpoint[];
	revision: string | null;
}

export interface EvaluationSummary {
	evaluations: EvaluationTables;
	revision: string | null;
}

export function balancesQueryKey(scope = getUserScope(), asOf?: string) {
	return [...userResourceKey("balances", scope), asOf ?? todayIso()] as const;
}

export function balancesOptions(scope = getUserScope(), asOf?: string) {
	const currentDate = asOf ?? todayIso();
	return queryOptions({
		...defaults,
		queryKey: balancesQueryKey(scope, asOf),
		staleTime: (query: { state: { dataUpdatedAt: number } }) =>
			asOf === undefined
				? nextUtcMidnight(query.state.dataUpdatedAt) - query.state.dataUpdatedAt
				: Infinity,
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<AccountBalances> => {
				const result = normalizeAccountBalances(
					(await listAccountBalances({ asOf: currentDate }, { signal })).data,
				);
				return {
					accounts: result.accounts,
					asOf: result.asOf,
					revision: result.revision,
				};
			},
		}),
	});
}

export function transactionsOptions(
	scope = getUserScope(),
	filters: { accountId?: string } = {},
) {
	const { accountId } = filters;
	return queryOptions({
		...defaults,
		queryKey: [...userResourceKey("transactions", scope), accountId ?? ""],
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<TransactionList> => {
				const result = normalizeTransactionList(
					(
						await listTransactions(accountId ? { accountId } : {}, {
							signal,
						})
					).data,
				);
				return {
					transactions: result.transactions,
					revision: result.revision,
				};
			},
		}),
	});
}

export function schedulesOptions(
	scope = getUserScope(),
	filters: { accountId?: string } = {},
) {
	const { accountId } = filters;
	return queryOptions({
		...defaults,
		queryKey: [...userResourceKey("rules", scope), accountId ?? ""],
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<ScheduleList> => {
				const result = normalizeScheduleList(
					(await listSchedules(accountId ? { accountId } : {}, { signal }))
						.data,
				);
				return {
					schedules: result.schedules,
					revision: result.revision,
				};
			},
		}),
	});
}

export function purchasesOptions(scope = getUserScope()) {
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("purchases", scope),
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<PurchaseList> => {
				const result = normalizePlannedPurchases(
					(await listPlannedPurchases({ signal })).data,
				);
				return {
					plannedPurchases: result.plannedPurchases.map(normalizePurchase),
					revision: result.revision,
				};
			},
		}),
	});
}

export function catalogOptions(scope = getUserScope()) {
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("catalog", scope),
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<TransactionCatalog> => {
				const result = normalizeTransactionCatalog(
					(await listTransactionCatalog({ signal })).data,
				);
				return {
					items: result.items,
					revision: result.revision,
				};
			},
		}),
	});
}

export interface PaymentTermsList {
	paymentTerms: PaymentTerms[];
	revision: string | null;
}

/** The narrow terms read replaces a full financial-model fetch. */
export function paymentTermsOptions(scope = getUserScope()) {
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("terms", scope),
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<PaymentTermsList> => {
				const result = normalizePaymentTermsList(
					(await listPaymentTerms({ signal })).data,
				);
				return {
					paymentTerms: result.paymentTerms,
					revision: result.revision ?? null,
				};
			},
		}),
	});
}

export function useAccountBalances(options: { asOf?: string } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...balancesOptions(scope, options.asOf),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function getAccountBalances(scope = getUserScope()) {
	return scope.status === "ready"
		? serverQueryClient().getQueryData<AccountBalances>(balancesQueryKey(scope))
		: undefined;
}

/**
 * Refetch every revision-bearing list the readers compare. Every model
 * write moves the single shared revision, and readers that compare
 * revisions across lists (Safe Spending, spending review, the projection)
 * stay pending until balances, transactions, schedules, and checkpoints
 * all agree — so both save refreshes fetch the full set through this one
 * helper instead of drifting apart. Callers add only their extra
 * invalidations (the transactions refresh also invalidates the catalog).
 */
async function refreshRevisionLists(
	scope: ReturnType<typeof getUserScope>,
	extraInvalidate: readonly (readonly unknown[])[] = [],
): Promise<void> {
	await refreshQueries({
		scope,
		invalidate: [
			userResourceKey("balances", scope),
			userResourceKey("transactions", scope),
			userResourceKey("rules", scope),
			userResourceKey("checkpoints", scope),
			...extraInvalidate,
		],
		fetch: [
			balancesOptions(scope),
			transactionsOptions(scope),
			schedulesOptions(scope),
			checkpointsOptions(scope),
		],
	});
}

/**
 * Refresh the accounts view after a save. Marking the rows stale is not
 * enough: nothing refetches them until the next remount.
 */
export async function refreshAccounts(): Promise<void> {
	const scope = getUserScope();
	await refreshRevisionLists(scope);
}

export function useTransactions(filters: { accountId?: string } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...transactionsOptions(scope, filters),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function useSchedules(filters: { accountId?: string } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...schedulesOptions(scope, filters),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function usePlannedPurchases(options: { enabled?: boolean } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...purchasesOptions(scope),
			enabled: options.enabled ?? scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function useTransactionCatalog() {
	const scope = useUserScope();
	return useQuery(
		{
			...catalogOptions(scope),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function usePaymentTerms(options: { enabled?: boolean } = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...paymentTermsOptions(scope),
			enabled: options.enabled ?? scope.status === "ready",
		},
		serverQueryClient(),
	);
}

/**
 * Refresh the payment-terms view after a save or remove: the row
 * refetches. Marking the row stale is not enough: nothing
 * refetches it until the next remount.
 */
export async function refreshPaymentTerms(): Promise<void> {
	const scope = getUserScope();
	await refreshQueries({
		scope,
		invalidate: [userResourceKey("terms", scope)],
		fetch: [paymentTermsOptions(scope)],
	});
}

/**
 * Refresh the transactions view after a save: the full revision-bearing
 * set refetches through the shared helper, plus the catalog invalidation.
 * Marking the rows stale is not enough: nothing refetches them until the
 * next remount.
 */
export async function refreshTransactions(): Promise<void> {
	const scope = getUserScope();
	await refreshRevisionLists(scope, [userResourceKey("catalog", scope)]);
}

export function checkpointsOptions(
	scope = getUserScope(),
	filters: ListCheckpointsParams = {},
) {
	const { accountId, since, until } = filters;
	return queryOptions({
		...defaults,
		queryKey: [
			...userResourceKey("checkpoints", scope),
			accountId ?? "",
			since ?? "",
			until ?? "",
		],
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<CheckpointList> => {
				const result = normalizeCheckpointList(
					(
						await listCheckpoints(
							{
								...(accountId ? { accountId } : {}),
								...(since ? { since } : {}),
								...(until ? { until } : {}),
							},
							{ signal },
						)
					).data,
				);
				return {
					checkpoints: result.checkpoints,
					revision: result.revision,
				};
			},
		}),
	});
}

export function evalSummaryOptions(scope = getUserScope()) {
	return queryOptions({
		...defaults,
		queryKey: userResourceKey("eval-summary", scope),
		queryFn: scopedQueryFn({
			scope,
			message: USER_CHANGED,
			fetch: async (signal): Promise<EvaluationSummary> => {
				const result = normalizeEvaluationSummary(
					(await listEvaluationSummary({ signal })).data,
				);
				const tables = result.evaluations;
				// Generated per-kind instances pass through.
				const evaluations = {} as EvaluationTables;
				const out = evaluations as unknown as Record<string, unknown>;
				for (const kind of EVALUATION_KINDS) {
					out[kind] = tables[kind];
				}
				return {
					evaluations,
					revision: result.revision,
				};
			},
		}),
	});
}

export function useCheckpoints(filters: ListCheckpointsParams = {}) {
	const scope = useUserScope();
	return useQuery(
		{
			...checkpointsOptions(scope, filters),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function getCheckpoints(
	scope = getUserScope(),
	filters: ListCheckpointsParams = {},
) {
	const { accountId, since, until } = filters;
	return scope.status === "ready"
		? serverQueryClient().getQueryData<CheckpointList>([
				...userResourceKey("checkpoints", scope),
				accountId ?? "",
				since ?? "",
				until ?? "",
			])
		: undefined;
}

export function useEvaluationSummary() {
	const scope = useUserScope();
	return useQuery(
		{
			...evalSummaryOptions(scope),
			enabled: scope.status === "ready",
		},
		serverQueryClient(),
	);
}

export function getEvaluationSummary(scope = getUserScope()) {
	return scope.status === "ready"
		? serverQueryClient().getQueryData<EvaluationSummary>(
				userResourceKey("eval-summary", scope),
			)
		: undefined;
}

/**
 * Refresh the evaluations view after a save: the summary refetches for the
 * grids. Marking the row stale is not enough: nothing refetches it
 * until the next remount.
 */
export async function refreshEvaluations(): Promise<void> {
	const scope = getUserScope();
	await refreshQueries({
		scope,
		invalidate: [userResourceKey("eval-summary", scope)],
		fetch: [evalSummaryOptions(scope)],
	});
}

export function getScheduleList(scope = getUserScope()) {
	return scope.status === "ready"
		? serverQueryClient().getQueryData<ScheduleList>([
				...userResourceKey("rules", scope),
				"",
			])
		: undefined;
}

export function getPaymentTermsList(scope = getUserScope()) {
	return scope.status === "ready"
		? serverQueryClient().getQueryData<PaymentTermsList>(
				userResourceKey("terms", scope),
			)
		: undefined;
}

export function getPaymentTermsForAccount(
	accountId: string,
	scope = getUserScope(),
) {
	return (
		getPaymentTermsList(scope)?.paymentTerms.find(
			(row) => row.accountId === accountId,
		) ?? null
	);
}
