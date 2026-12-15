import { useMemo } from "react";
import {
	displayIdMap,
	toDisplayAccounts,
	toDisplayTransaction,
} from "../domain/accountDisplay.ts";
import {
	balanceRowToDisplay,
	plannedPurchaseRowToDisplay,
} from "../api/adapter.ts";
import {
	scheduleToDisplay,
	transactionStartDateOf,
	transactionToDisplay,
} from "../domain/transactionRows.ts";
import type { ScheduleRow } from "@/api/generated/model/scheduleRow.ts";
import type {
	Account,
	Evaluation,
	PlannedPurchase,
	Transaction,
} from "../domain/model.ts";
import { summaryEvaluations } from "./evaluationQueries.ts";
import { savedStartDateFromRows } from "./projectionSource.ts";
import {
	useAccountBalances,
	useCheckpoints,
	useEvaluationSummary,
	usePlannedPurchases,
	useSchedules,
	useTransactions,
} from "./workspaceResources.ts";

/**
 * Saved rows for display, one hook per resource. Each hook returns null
 * while its query has no data (not loaded) and a possibly empty array once
 * loaded. Accounts come from balance rows, transactions from the transaction
 * query, evaluations from the evaluation summary, and purchases and the
 * start date from the saved financial model.
 *
 * Each row kind maps to display shapes exactly once in this module, at the
 * row-query boundary. Views read these hooks instead of re-wrapping rows at
 * call sites, so saved grids render identical values from one mapping.
 *
 * Outputs are referentially stable for unchanged query data: selection and
 * form memos plus effects can depend on them without re-running every
 * render.
 */

/** One balance-query owner with its saved display-account derivation. The
 * component-to-display id map is built in the same memo as the accounts, so
 * row mapping reads it instead of rebuilding or rescanning per row. */
export function useSavedAccountsQuery() {
	const query = useAccountBalances();
	const derived = useMemo(() => {
		if (!query.data) return { accounts: null, displayIds: null } as const;
		const accounts = toDisplayAccounts(
			query.data.accounts.map(balanceRowToDisplay),
		);
		return { accounts, displayIds: displayIdMap(accounts) } as const;
	}, [query.data]);
	return { query, accounts: derived.accounts, displayIds: derived.displayIds };
}

/** Saved balance rows as display accounts. */
export function useSavedAccounts(): Account[] | null {
	return useSavedAccountsQuery().accounts;
}

function useMappedSavedTransactions(
	displayIds: ReadonlyMap<string, string> | null,
): Transaction[] | null {
	const list = useTransactions().data;
	return useMemo(
		() =>
			list
				? list.transactions.map((row) =>
						toDisplayTransaction(
							transactionToDisplay(row),
							displayIds ?? new Map<string, string>(),
						),
					)
				: null,
		[list, displayIds],
	);
}

/** Saved transaction query rows mapped with an already-owned account list.
 * The display id map is built once for the list, not scanned per row. */
export function useSavedTransactionsForAccounts(
	accounts: Account[] | null,
): Transaction[] | null {
	const displayIds = useMemo(() => displayIdMap(accounts ?? []), [accounts]);
	return useMappedSavedTransactions(displayIds);
}

/**
 * Saved recurrence rules as display transactions. Each rule kind maps once
 * here at the row-query boundary; views read this hook instead of
 * re-wrapping savedState rows at call sites.
 */
export function useSavedScheduleTransactions(): Transaction[] | null {
	const { accounts, displayIds } = useSavedAccountsQuery();
	const rules = useSavedSchedules();
	return useMemo(
		() =>
			rules === null || accounts === null || displayIds === null
				? null
				: rules.map((rule) =>
						toDisplayTransaction(scheduleToDisplay(rule), displayIds),
					),
		[rules, accounts, displayIds],
	);
}

/** Saved transaction query rows as display transactions. */
export function useSavedTransactions(): Transaction[] | null {
	return useMappedSavedTransactions(useSavedAccountsQuery().displayIds);
}

/**
 * Saved recurrence rules as the canonical rule rows. They are not display
 * transactions; callers that need the shared row views read
 * useSavedScheduleTransactions and read cadence directly from the rule.
 */
export function useSavedSchedules(): ScheduleRow[] | null {
	return useSchedules().data?.schedules ?? null;
}

/** Saved evaluation summary rows as display evaluations. */
export function useSavedEvaluations(): Evaluation[] | null {
	const summary = useEvaluationSummary().data;
	return useMemo(
		() => (summary ? summaryEvaluations(summary) : null),
		[summary],
	);
}

/** Saved purchases as display rows. */
export function useSavedPurchases(): PlannedPurchase[] | null {
	const list = usePlannedPurchases().data;
	return useMemo(() => {
		if (!list) return null;
		return [...list.plannedPurchases]
			.sort((left, right) => left.priority - right.priority)
			.map(plannedPurchaseRowToDisplay);
	}, [list]);
}

/** Saved projection start date from the narrow row queries. */
export function useSavedStartDate(): string | null {
	const checkpoints = useCheckpoints().data?.checkpoints ?? null;
	const schedules = useSchedules().data?.schedules ?? null;
	const transactions = useTransactions().data?.transactions ?? null;
	return useMemo(() => {
		if (checkpoints === null || schedules === null || transactions === null)
			return null;
		const firstTransaction = transactions[0];
		return savedStartDateFromRows({
			checkpoints,
			schedules,
			firstTransactionStartDate: firstTransaction
				? transactionStartDateOf(firstTransaction)
				: undefined,
		});
	}, [checkpoints, schedules, transactions]);
}
