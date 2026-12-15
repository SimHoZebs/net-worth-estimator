import type { ReactNode } from "react";
import type { SafeSpendingCash } from "@/api/generated/model/safeSpendingCash.ts";
import type { SafeSpendingDueItem } from "@/api/generated/model/safeSpendingDueItem.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SegmentedBar, type BarSegment } from "@/components/SegmentedBar.tsx";
import { exactMoney } from "@/domain/format.ts";
import type { Account } from "@/domain/model.ts";
import { useSavedPurchases } from "@/state/savedState.ts";
import { amountText } from "./amountText.ts";
import { BudgetMetric, budgetDate } from "./budgetDisplay.tsx";
import { cardName } from "./cardOrder.ts";
import { firstOfNextMonth } from "./SafeSpendingBudget.tsx";
import { PaycheckSection } from "./PaycheckSection.tsx";
import {
	closingDayMissingText,
	dueBeforeLabel,
	reasonNoteMessages,
	SAFE_SPENDING_LABELS as labels,
} from "./safeSpendingLabels.ts";
import { SafeSpendingReasonNote } from "./SafeSpendingReasonNote.tsx";

/** `<Mon D>` for an ISO calendar date; the raw value when unparseable. */
function monthDay(value: string): string {
	return budgetDate(value) ?? value;
}

/** `Cash $X · Today's paycheck $Y` cash-pool line; today's paycheck only when one lands today. */
function cashPoolCaption(cash: SafeSpendingCash): string {
	const parts = [`${labels.cash} ${amountText(cash.available)}`];
	if (cash.paycheckToday != null)
		parts.push(`${labels.todaysPaycheck} ${amountText(cash.paycheckToday)}`);
	return parts.join(" · ");
}

/**
 * One `<Mon D> <name>` label per counted due contribution. Bills use the
 * served bill name; statements name the card's `statement`; purchases use
 * the purchase's display name, resolved the way PurchasePlanner resolves
 * purchase names (saved purchase name by id, raw id when unknown).
 */
export function dueItemLabel(
	item: SafeSpendingDueItem,
	accounts: readonly Account[],
	purchaseName: (purchaseId: string) => string,
): string {
	const date = monthDay(item.date);
	if (item.kind === "bill") return `${date} ${item.name ?? ""}`.trim();
	if (item.kind === "statement") {
		const cardId = item.cardAccountId ?? "";
		const name = cardId ? cardName(accounts, cardId) : "";
		return `${date} ${name} statement`.trim();
	}
	const purchaseId = item.purchaseId ?? "";
	return `${date} ${purchaseId ? purchaseName(purchaseId) : ""}`.trim();
}

/**
 * Details-tab breakdowns above the transaction list: the spare-cash
 * decomposition (cash now, today's paycheck when present, every counted
 * due contribution, spare cash) and one full paycheck breakdown per shown
 * paycheck. The served `shownPaychecks` dates are wider than the card's
 * shown-paycheck set: paychecks without an open card cycle still render
 * here.
 */
export function SafeSpendingBreakdown({
	summary,
	accounts,
}: {
	summary: SafeSpendingSummary;
	accounts: Account[];
}) {
	const savedPurchases = useSavedPurchases();
	const purchaseNames = new Map(
		(savedPurchases ?? []).map((purchase) => [purchase.id, purchase.name]),
	);
	const purchaseName = (purchaseId: string): string =>
		purchaseNames.get(purchaseId) ?? purchaseId;

	const cash = summary.cash;
	const dueItems = cash.dueItems ?? [];
	const billsVisibleBefore = firstOfNextMonth(summary.cashAsOf);
	// The ledger owner serves which paychecks this breakdown shows; the
	// month-end cutoff above only filters itemized bill rows inside them.
	const shownDates = new Set(summary.shownPaychecks ?? []);
	const paychecks = (summary.paychecks ?? []).filter((paycheck) =>
		shownDates.has(paycheck.date),
	);
	const cardOrder = summary.effectiveCardAccountIds ?? [];
	const dueBefore = cash.dueBeforeNextPaycheck;
	const spare = cash.spare;
	// The bar splits cash now into due + spare; it draws only when every
	// share is known and nonnegative, otherwise the dl rows remain alone.
	let cashBar: ReactNode = null;
	if (
		cash.available != null &&
		dueBefore != null &&
		spare != null &&
		spare >= 0 &&
		dueBefore >= 0
	) {
		const dueLabel = dueBeforeLabel(budgetDate(summary.nextPaycheck));
		// Bills read as stripes, spare cash as dots; tones match paycheckBudgetGraph.
		const segments: BarSegment[] = [
			{
				label: dueLabel,
				amount: dueBefore,
				tone: "orange",
				pattern: "stripes",
				testId: "spare-cash-due",
			},
			{
				label: labels.spareCash,
				amount: spare,
				tone: "plum",
				pattern: "dots",
				testId: "spare-cash-amount",
			},
		];
		const caption = cashPoolCaption(cash);
		cashBar = (
			<div data-testid="spare-cash-graph">
				<SegmentedBar
					caption={caption}
					formatAmount={exactMoney}
					ariaLabel={`${caption}. ${dueLabel} ${exactMoney(dueBefore)}. ${labels.spareCash} ${exactMoney(spare)}.`}
					segments={segments}
				/>
			</div>
		);
	}

	return (
		<div className="grid content-start gap-6">
			<SafeSpendingReasonNote
				messages={reasonNoteMessages(summary.reasons, "details")}
			/>
			<section aria-label="Spare cash breakdown" className="grid gap-2">
				<h3 className="m-0 text-sm font-semibold">Spare cash breakdown</h3>
				{cashBar}
				<dl className="m-0 grid text-sm">
					<BudgetMetric
						label={labels.cash}
						value={cash.available}
						testId="details-spare-cash-available"
					/>
					{cash.paycheckToday != null && (
						<BudgetMetric
							label={labels.todaysPaycheck}
							value={cash.paycheckToday}
							testId="details-todays-paycheck"
						/>
					)}
					<BudgetMetric
						label={dueBeforeLabel(budgetDate(summary.nextPaycheck))}
						value={cash.dueBeforeNextPaycheck}
						testId="details-due-before"
					/>
					{dueItems.map((item, index) => (
						<div
							key={`${item.kind}-${item.date}-${item.billId ?? item.purchaseId ?? item.cardAccountId ?? item.name ?? index}`}
							className="pl-4"
						>
							<BudgetMetric
								label={dueItemLabel(item, accounts, purchaseName)}
								value={item.amount}
								testId={`details-due-item-${index}`}
							/>
						</div>
					))}
					<BudgetMetric
						label={labels.spareCash}
						value={cash.spare}
						testId="details-spare-cash"
					/>
				</dl>
			</section>
			{paychecks.length > 0 && (
				<section aria-label="Per-paycheck breakdown" className="grid gap-4">
					<h3 className="m-0 text-sm font-semibold">Per-paycheck breakdown</h3>
					<div className="grid gap-5">
						{paychecks.map((paycheck) => (
							<PaycheckSection
								key={paycheck.date}
								paycheck={paycheck}
								accounts={accounts}
								cardOrder={cardOrder}
								billsVisibleBefore={billsVisibleBefore}
								leftMissingText={closingDayMissingText(summary.reasons)}
							/>
						))}
					</div>
				</section>
			)}
		</div>
	);
}
