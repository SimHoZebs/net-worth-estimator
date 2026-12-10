import { useContext, useEffect, useState } from "react";
import {
	useMutation,
	useQuery,
	type UseQueryResult,
} from "@tanstack/react-query";
import {
	getFinancialProfile,
	searchCities,
	setFinancialProfile,
} from "@/api/generated/endpoints.ts";
import {
	type CitySearchResult,
	type FinancialProfile,
	type FinancialProfileView,
	normalizeCitySearchResult,
	normalizeFinancialProfileView,
	toGeneratedFinancialProfile,
} from "@/api/contracts.ts";
import {
	getUserScope,
	subscribeUserScope,
	type UserScope,
} from "@/auth/resourceScope.ts";
import { SessionContext, type Session } from "@/auth/sessionContext.ts";
import { scopedQueryFn, userResourceKey } from "@/state/scopedState.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";
import { useUserScope } from "@/state/useUserScope.ts";

/**
 * Server-owned financial profile ("About you"), scoped like safe-spending
 * settings: the query key carries the verified user scope, a scope change
 * removes the previous owner's profile synchronously, and a session that
 * does not match the scoped user never enables the query. Reads enable for
 * the provisioned guest scope too (its safe-spending summary uses the same
 * goal); only onboarding additionally requires an authenticated session.
 */
export function financialProfileKey(scope = getUserScope()) {
	return ["financial-profile", scope.key] as const;
}

function profileScopeReady(
	scope: UserScope,
	session: Session | null | undefined,
): boolean {
	if (scope.status !== "ready" || scope.resource == null) return false;
	if (session == null) return true;
	return (
		session.allowed &&
		session.user.subject === scope.subject &&
		session.resource.id === scope.resource.id
	);
}

function financialProfileOptions(scope: UserScope) {
	return {
		queryKey: financialProfileKey(scope),
		retry: false,
		queryFn: scopedQueryFn({
			scope,
			fetch: async (signal) =>
				normalizeFinancialProfileView(
					(await getFinancialProfile({ signal })).data,
				),
		}),
	};
}

export interface FinancialProfileState {
	query: UseQueryResult<FinancialProfileView>;
	profile: FinancialProfile | null;
	likelyIncome: FinancialProfileView["likelyIncome"];
	likelyIncomeUnavailable: FinancialProfileView["likelyIncomeUnavailable"];
	isEnabled: boolean;
	scopeKey: string;
	saving: boolean;
	saveProfile: (profile: FinancialProfile) => Promise<FinancialProfileView>;
}

export function useFinancialProfile(
	sessionArg?: Session | null,
): FinancialProfileState {
	const context = useContext(SessionContext);
	const session =
		sessionArg !== undefined ? sessionArg : (context?.session ?? null);
	const scope = useUserScope();
	const client = serverQueryClient();
	const key = financialProfileKey(scope);
	const enabled = profileScopeReady(scope, session);
	const query = useQuery(
		{ ...financialProfileOptions(scope), enabled },
		client,
	);
	const save = useMutation(
		{
			gcTime: 0,
			retry: false,
			mutationKey: [...key, "save"],
			mutationFn: async (
				profile: FinancialProfile,
			): Promise<FinancialProfileView> => {
				if (scope !== getUserScope() || !profileScopeReady(scope, session))
					throw new Error("The active user changed.");
				const saved = normalizeFinancialProfileView(
					(await setFinancialProfile(toGeneratedFinancialProfile(profile)))
						.data,
				);
				if (scope !== getUserScope())
					throw new Error("The active user changed.");
				return saved;
			},
			onSuccess: (view) => {
				if (scope !== getUserScope()) return;
				client.setQueryData(key, view);
				// The monthly goal changes each paycheck's share, so the
				// safe-spending summary must be re-read.
				void client.invalidateQueries({
					queryKey: userResourceKey("safe-spending-summary", scope),
				});
			},
		},
		client,
	);
	return {
		query,
		profile: query.data?.profile ?? null,
		likelyIncome: query.data?.likelyIncome ?? null,
		likelyIncomeUnavailable: query.data?.likelyIncomeUnavailable,
		isEnabled: enabled,
		scopeKey: scope.key,
		saving: save.isPending,
		saveProfile: save.mutateAsync,
	};
}

function useDebouncedValue<T>(value: T, delayMs: number): T {
	const [debounced, setDebounced] = useState(value);
	useEffect(() => {
		if (debounced === value) return;
		const timer = setTimeout(() => setDebounced(value), delayMs);
		return () => clearTimeout(timer);
	}, [value, debounced, delayMs]);
	return debounced;
}

export interface CitySearchState {
	cities: CitySearchResult["cities"];
	isFetching: boolean;
	isError: boolean;
	query: UseQueryResult<CitySearchResult>;
}

/** Debounced (250 ms) city prefix search; under two characters never fetches. */
export function useCitySearch(
	text: string,
	sessionArg?: Session | null,
): CitySearchState {
	const context = useContext(SessionContext);
	const session =
		sessionArg !== undefined ? sessionArg : (context?.session ?? null);
	const scope = useUserScope();
	const debounced = useDebouncedValue(text.trim(), 250);
	const enabled = profileScopeReady(scope, session) && debounced.length >= 2;
	const query = useQuery(
		{
			queryKey: ["financial-profile-cities", scope.key, debounced] as const,
			enabled,
			staleTime: 60_000,
			retry: false,
			queryFn: scopedQueryFn({
				scope,
				fetch: async (signal) =>
					normalizeCitySearchResult(
						(await searchCities({ q: debounced, limit: 10 }, { signal })).data,
					),
			}),
		},
		serverQueryClient(),
	);
	return {
		cities: query.data?.cities ?? [],
		isFetching: query.isFetching,
		isError: query.isError,
		query,
	};
}

function bindFinancialProfile(): void {
	const scope = getUserScope();
	const cache = serverQueryClient();
	void cache.cancelQueries({ queryKey: ["financial-profile"] });
	cache.removeQueries({ queryKey: ["financial-profile"] });
	if (scope.status === "ready")
		void cache.fetchQuery(financialProfileOptions(scope)).catch(() => {});
}

subscribeUserScope(bindFinancialProfile);
bindFinancialProfile();

/** Test hook: restores financial profile state between cases. */
export function resetFinancialProfile(): void {
	serverQueryClient().removeQueries({ queryKey: ["financial-profile"] });
	serverQueryClient().removeQueries({
		queryKey: ["financial-profile-cities"],
	});
}
