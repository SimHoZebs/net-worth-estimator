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
 * Details tab shows them when inside the served shown paychecks. No contiguity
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
