import { AccountEntry } from "@/components/AccountEntry.tsx";
import type { Account } from "@/domain/model.ts";
import { BudgetColumns, budgetDate } from "./budgetDisplay.tsx";
import type { CardCyclePaycheck, CardCycleStatementRow } from "./cardCycles.ts";
import { dateLabel } from "./cardCycles.ts";
import { PaycheckBills } from "./PaycheckBills.tsx";
import {
	afterSavingsGoalToneClass,
	fromIncomeCents,
} from "./paycheckAmounts.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

function CycleRow({
	row,
	accounts,
}: {
	row: CardCycleStatementRow;
	accounts: readonly Account[];
}) {
	const account = accounts.find(
		(candidate) => candidate.id === row.cardAccountId,
	) ?? {
		id: row.cardAccountId,
		kind: "credit_card" as const,
		color: null,
	};
	return (
		<AccountEntry
			account={account}
			name={row.name}
			caption={`${dateLabel(row.start)} – ${dateLabel(row.close)}`}
			testId={row.testId}
		/>
	);
}

function PaycheckCycles({
	group,
	accounts,
	visibleBefore,
	leftMissingText,
}: {
	group: CardCyclePaycheck;
	accounts: readonly Account[];
	visibleBefore?: string;
	leftMissingText?: string;
}) {
	const { paycheck, left, cycles } = group;
	const paycheckLabel = budgetDate(paycheck.date) ?? paycheck.date;
	const heading = `${paycheckLabel} paycheck`;
	const incomeCents = fromIncomeCents(left, paycheck.savingsGoal);
	return (
		<section aria-label={heading} className="grid gap-2">
			<h3 className="m-0 text-sm font-semibold">{heading}</h3>
			<BudgetColumns
				caption={labels.leftForCardSpending}
				columns={[
					{
						label: labels.fromIncome,
						value: incomeCents === null ? null : incomeCents / 100,
						testId: `paycheck-from-income-${paycheck.date}`,
					},
					{
						label: labels.afterSavingsGoal,
						value: left,
						testId: `paycheck-left-${paycheck.date}`,
						className: afterSavingsGoalToneClass(left, paycheck.savingsGoal),
						missingText: leftMissingText,
					},
				]}
			/>
			{cycles.length > 0 && (
				<ul className="m-0 grid list-none gap-1 p-0">
					{cycles.map((row) => (
						<CycleRow key={row.testId} row={row} accounts={accounts} />
					))}
				</ul>
			)}
			<PaycheckBills
				bills={paycheck.bills ?? []}
				visibleBefore={visibleBefore}
			/>
		</section>
	);
}

/**
 * Every shown paycheck (paying an open card cycle): open cycles plus
 * bills, grouped under its paycheck.
 */
export function CardCycles({
	paychecks,
	accounts,
	visibleBefore,
	leftMissingText,
}: {
	paychecks: readonly CardCyclePaycheck[];
	accounts: readonly Account[];
	/** Hide bill rows dated on or after this UTC YYYY-MM-DD date. */
	visibleBefore?: string;
	/** Copy for a null left naming why it is unknown (e.g. a card with no closing day). */
	leftMissingText?: string;
}) {
	return (
		<>
			{paychecks.map((group) => (
				<PaycheckCycles
					key={group.paycheck.date}
					group={group}
					accounts={accounts}
					visibleBefore={visibleBefore}
					leftMissingText={leftMissingText}
				/>
			))}
		</>
	);
}
