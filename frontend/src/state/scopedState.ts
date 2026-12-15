import type { FetchQueryOptions } from "@tanstack/react-query";
import { UserScopeError } from "@/api/scopedRequest.ts";
import { getUserScope, type UserScope } from "@/auth/resourceScope.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";

const RESOURCE_CHANGED =
	"The active resource changed or the request was canceled.";

export type UserResourceKind =
	| "status"
	| "presets"
	| "resolvers"
	| "balances"
	| "transactions"
	| "rules"
	| "purchases"
	| "terms"
	| "catalog"
	| "eval-summary"
	| "checkpoints"
	| "safe-spending-summary"
	| "spending-review";

export function userResourceKey(
	kind: UserResourceKind,
	scope = getUserScope(),
) {
	return ["user-resources", scope.key, kind] as const;
}

/**
 * Guard against a response fetched for a scope that is no longer current.
 * Throws the shared scope error so callers that stay silent for retired
 * scopes keep recognizing it after routing through this guard.
 */
export function assertCurrentScope(
	scope: UserScope,
	signal?: AbortSignal,
	message = RESOURCE_CHANGED,
): void {
	if (scope !== getUserScope() || scope.status !== "ready" || signal?.aborted)
		throw new UserScopeError(message);
}

/**
 * Wrap one query fetch with the shared scope guards. The endpoint call and
 * every error/pending/notification decision stay with the caller. `assertBefore`
 * is for reads that must also reject a stale scope before issuing a request.
 * The `fetch` parameter here is an injected callback, never the network
 * global; .oxlintrc.json exempts this file from no-restricted-globals for it.
 */
export function scopedQueryFn<T>({
	scope,
	fetch,
	message = RESOURCE_CHANGED,
	assertBefore = false,
	onError,
}: {
	scope: UserScope;
	fetch: (signal: AbortSignal) => Promise<T>;
	message?: string;
	assertBefore?: boolean;
	onError?: (error: unknown, signal: AbortSignal) => void;
}): (context: { signal: AbortSignal }) => Promise<T> {
	return async ({ signal }) => {
		if (assertBefore) assertCurrentScope(scope, signal, message);
		let result: T;
		try {
			result = await fetch(signal);
		} catch (error) {
			onError?.(error, signal);
			throw error;
		}
		assertCurrentScope(scope, signal, message);
		return result;
	};
}

/**
 * Run a write behind one mutation key with the shared scope guards and
 * mutation marker. The caller owns the endpoint call, optimistic values, and
 * its success and error contracts. `onError` runs after execution;
 * `mutationOnError` runs as the mutation's own error callback. Callers that
 * previously returned a rejecting promise set `rethrow`.
 */
export async function runScopedMutation<T>({
	key,
	mutationFn,
	onError,
	mutationOnError,
	rethrow = false,
}: {
	key: readonly unknown[];
	mutationFn: () => Promise<T>;
	onError?: (error: unknown) => void | Promise<void>;
	mutationOnError?: (error: unknown) => void;
	rethrow?: boolean;
}): Promise<T | null> {
	const scope = getUserScope();
	if (scope.status === "pending") return null;
	const cache = serverQueryClient();
	const mutation = cache.getMutationCache().build(cache, {
		mutationKey: key,
		scope: { id: JSON.stringify(key) },
		mutationFn: async () => {
			if (scope !== getUserScope())
				throw new Error("The active resource changed.");
			return mutationFn();
		},
		onError: mutationOnError
			? (error: unknown) => {
					if (scope === getUserScope()) mutationOnError(error);
				}
			: undefined,
	});
	try {
		const result = await mutation.execute(undefined);
		if (scope !== getUserScope()) return null;
		return result as T;
	} catch (error) {
		if (scope === getUserScope()) await onError?.(error);
		if (rethrow) throw error;
		return null;
	}
}

/**
 * Explicit refresh of one scoped query. Pending scopes and the optional
 * forced stale-window reset live here; error policy stays at each call site.
 */
export async function fetchScopedQuery<
	TQueryFnData = unknown,
	TError = Error,
	TData = TQueryFnData,
	TQueryKey extends readonly unknown[] = readonly unknown[],
>(
	options: FetchQueryOptions<TQueryFnData, TError, TData, TQueryKey>,
	force = false,
): Promise<void> {
	const scope = getUserScope();
	if (scope.status === "pending") return;
	const cache = serverQueryClient();
	if (force)
		await cache.invalidateQueries({
			queryKey: options.queryKey,
			refetchType: "none",
		});
	if (scope !== getUserScope()) return;
	await cache.fetchQuery(options);
}

/**
 * Shared invalidate-then-refetch boilerplate. Each caller keeps its own
 * enabled condition, error policy and required-row rules. Settled results are
 * returned so a bulk reload can decide for itself which rows are required.
 */
export async function refreshQueries<T = unknown>({
	scope = getUserScope(),
	invalidate = [],
	fetch: fetchOptions = [],
	refetchType = "none",
	throwOnError = true,
}: {
	scope?: UserScope;
	invalidate?: readonly (readonly unknown[])[];
	fetch?: readonly FetchQueryOptions<any, any, any, any>[];
	refetchType?: "none" | "active" | "inactive" | "all";
	throwOnError?: boolean;
}): Promise<PromiseSettledResult<T>[]> {
	const cache = serverQueryClient();
	for (const queryKey of invalidate)
		await cache.invalidateQueries({ queryKey, refetchType });
	if (scope !== getUserScope() || scope.status !== "ready") return [];
	const settled = (await Promise.allSettled(
		fetchOptions.map((options) => cache.fetchQuery(options)),
	)) as PromiseSettledResult<T>[];
	if (throwOnError)
		for (const result of settled)
			if (result.status === "rejected") throw result.reason;
	return settled;
}
