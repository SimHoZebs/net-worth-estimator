import { AccountEntry } from "@/components/AccountEntry.tsx";
import type { Account } from "@/domain/model.ts";
import { BudgetMetric, budgetDate } from "./budgetDisplay.tsx";
import type { CardCyclePaycheck, CardCycleStatementRow } from "./cardCycles.ts";
import { dateLabel } from "./cardCycles.ts";
import { PaycheckBills } from "./PaycheckBills.tsx";
import {
	fromIncomeCents,
	savingsGoalStatus,
	savingsGoalStatusText,
	savingsGoalToneClass,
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
}: {
	group: CardCyclePaycheck;
	accounts: readonly Account[];
	visibleBefore?: string;
}) {
	const { paycheck, left, cycles } = group;
	const paycheckLabel = budgetDate(paycheck.date) ?? paycheck.date;
	const heading = `${paycheckLabel} paycheck`;
	const incomeCents = fromIncomeCents(left, paycheck.savingsGoal);
	const goalStatus = savingsGoalStatus(left, paycheck.savingsGoal);
	return (
		<section aria-label={heading} className="grid gap-2">
			<h3 className="m-0 text-sm font-semibold">{heading}</h3>
			<dl className="m-0 grid text-sm">
				<BudgetMetric
					label={labels.leftForCardSpending}
					value={incomeCents === null ? null : incomeCents / 100}
					testId={`paycheck-left-${paycheck.date}`}
				/>
				{goalStatus ? (
					<BudgetMetric
						label={labels.savingsGoal}
						value={null}
						testId={`paycheck-goal-status-${paycheck.date}`}
						display={{
							text: savingsGoalStatusText(goalStatus),
							className: savingsGoalToneClass(goalStatus) ?? undefined,
						}}
					/>
				) : null}
			</dl>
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
}: {
	paychecks: readonly CardCyclePaycheck[];
	accounts: readonly Account[];
	/** Hide bill rows dated on or after this UTC YYYY-MM-DD date. */
	visibleBefore?: string;
}) {
	return (
		<>
			{paychecks.map((group) => (
				<PaycheckCycles
					key={group.paycheck.date}
					group={group}
					accounts={accounts}
					visibleBefore={visibleBefore}
				/>
			))}
		</>
	);
}
