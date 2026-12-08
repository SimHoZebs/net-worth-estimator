import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { Account } from "@/domain/model.ts";
import { budgetDate } from "./budgetDisplay.tsx";
import { cardName, cardRank } from "./cardOrder.ts";

/** One currently accumulating tracked-card statement inside its paycheck. */
export interface CardCycleStatementRow {
	cardAccountId: string;
	/** Display name; the raw id when the account is gone. */
	name: string;
	/** First day of the card cycle, UTC YYYY-MM-DD. */
	start: string;
	/** Last day of the card cycle, UTC YYYY-MM-DD. */
	close: string;
	/** Stable `card-cycle-<cardId>-<close>` test id. */
	testId: string;
}

/** One shown paycheck with its left amount and currently open card cycles. */
export interface CardCyclePaycheck {
	paycheck: SafeSpendingPaycheck;
	/** Signed left for card spending; null when unknown. */
	left: number | null;
	/** Open cycles sorted by `close`, then effective card order. */
	cycles: CardCycleStatementRow[];
}

/** `<Mon D>` for an ISO calendar date; the raw value when unparseable. */
export function dateLabel(value: string): string {
	return budgetDate(value) ?? value;
}

function statementsOf(paycheck: SafeSpendingPaycheck) {
	return paycheck.statements ?? [];
}

function hasOpenStatement(paycheck: SafeSpendingPaycheck): boolean {
	return statementsOf(paycheck).some((s) => s.kind === "open");
}

function hasVisibleBill(
	paycheck: SafeSpendingPaycheck,
	visibleBefore: string | undefined,
): boolean {
	const bills = paycheck.bills ?? [];
	return bills.some(
		(bill) => visibleBefore == null || bill.date < visibleBefore,
	);
}

function findLastIndex(
	items: readonly SafeSpendingPaycheck[],
	predicate: (item: SafeSpendingPaycheck) => boolean,
): number {
	for (let index = items.length - 1; index >= 0; index -= 1) {
		if (predicate(items[index]!)) return index;
	}
	return -1;
}

/**
 * Details-tab slice of `summary.paychecks` (ascending). Contiguous slice.
 * Start is the earliest of the first paycheck paying an open statement,
 * the default paycheck, and the latest received paycheck when any of its
 * bill rows is visible under `visibleBefore`; end is the later of the
 * last paycheck paying an open statement and the same inclusions. The
 * default paycheck is the first not yet received, or the last published
 * one when all are received. Later paychecks are omitted. With no open
 * cycle on any paycheck the range is the default paycheck plus that
 * received paycheck when it has visible bills; closed and scheduled
 * statements do not extend the range. Wider than the card's `buildCardCyclePaychecks`:
 * paychecks without an open cycle still render here.
 */
export function shownPaychecks(
	summary: SafeSpendingSummary,
	visibleBefore?: string,
): SafeSpendingPaycheck[] {
	const paychecks = summary.paychecks ?? [];
	if (paychecks.length === 0) return [];
	const firstOpen = paychecks.findIndex(hasOpenStatement);
	const lastOpen = findLastIndex(paychecks, hasOpenStatement);
	let defaultIndex = paychecks.findIndex((paycheck) => !paycheck.received);
	if (defaultIndex === -1) defaultIndex = paychecks.length - 1;
	let first: number;
	if (firstOpen === -1) first = defaultIndex;
	else first = Math.min(firstOpen, defaultIndex);
	let last: number;
	if (lastOpen === -1) last = defaultIndex;
	else last = Math.max(lastOpen, defaultIndex);
	// Bills on the latest received paycheck need a paycheck section when
	// any row survives the itemized-row cutoff.
	const latestReceivedIndex = findLastIndex(
		paychecks,
		(paycheck) => paycheck.received,
	);
	if (
		latestReceivedIndex !== -1 &&
		hasVisibleBill(paychecks[latestReceivedIndex]!, visibleBefore)
	) {
		first = Math.min(first, latestReceivedIndex);
		last = Math.max(last, latestReceivedIndex);
	}
	first = Math.max(0, first);
	last = Math.min(paychecks.length - 1, last);
	return paychecks.slice(first, last + 1);
}

function compareStatements(
	first: SafeSpendingPaycheckStatement,
	second: SafeSpendingPaycheckStatement,
	cardOrder: readonly string[],
): number {
	if (first.close !== second.close) return first.close < second.close ? -1 : 1;
	// Unknown cards sort after ordered ones; ties keep served order.
	return (
		cardRank(first.cardAccountId, cardOrder) -
		cardRank(second.cardAccountId, cardOrder)
	);
}

function statementRow(
	statement: SafeSpendingPaycheckStatement,
	accounts: readonly Account[],
): CardCycleStatementRow {
	return {
		cardAccountId: statement.cardAccountId,
		name: cardName(accounts, statement.cardAccountId),
		start: statement.start,
		close: statement.close,
		testId: `card-cycle-${statement.cardAccountId}-${statement.close}`,
	};
}

/**
 * Grouped Card cycles model. Only paychecks paying at least one open
 * card statement, in ledger order. Per paycheck, open statements sort by
 * `close` ascending, tie-broken by effective card order. Closed and
 * scheduled statements are not rendered. Paychecks without an open cycle
 * are omitted from the card without changing any amount: their unpaid
 * bills dated before the next paycheck still count in Due before, and the
 * Details tab shows them when inside `shownPaychecks`. No contiguity
 * padding.
 */
export function buildCardCyclePaychecks(
	summary: SafeSpendingSummary,
	accounts: readonly Account[],
): CardCyclePaycheck[] {
	const cardOrder = summary.effectiveCardAccountIds ?? [];
	return (summary.paychecks ?? []).filter(hasOpenStatement).map((paycheck) => ({
		paycheck,
		left: paycheck.left,
		cycles: statementsOf(paycheck)
			.filter((statement) => statement.kind === "open")
			.sort((first, second) => compareStatements(first, second, cardOrder))
			.map((statement) => statementRow(statement, accounts)),
	}));
}
