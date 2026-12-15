import { Link } from "@tanstack/react-router";
import { useId } from "react";
import { AccountToggle } from "../../../components/AccountToggle.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import {
	Field,
	FieldError,
	FieldLegend,
	FieldSet,
} from "@/components/ui/field.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Input } from "@/components/ui/input.tsx";
import { exactMoney } from "../../../domain/format.ts";
import { literalAmountOf } from "../../../domain/transactionRows.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import { TogglePill } from "./TogglePill.tsx";
import { SAFE_SPENDING_NUMERIC_FIELDS } from "./safeSpendingDraft.ts";
import type { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";

/**
 * Configure view over the single draft owned by the detail sheet. The header
 * Save button submits this form through `formId`, so the draft stays in one
 * place across tab switches and discard handling.
 */
export function SafeSpendingConfigurePanel({
	formId,
	draft,
	disabled,
	monthlySavingsGoal,
}: {
	formId: string;
	draft: ReturnType<typeof useSafeSpendingDraft>;
	disabled: boolean;
	/** Monthly goal from the financial profile; undefined while it loads. */
	monthlySavingsGoal?: number;
}) {
	const fieldId = useId();
	const {
		numericInputs,
		dirtyNumericFields,
		dirtyTrackedIds,
		dirtySpendingIds,
		dirtyIncomeIds,
		dirtyBillIds,
		saveFailed,
		setNumericValue,
		save,
		selections: {
			cards,
			trackedIds,
			spendableAccounts,
			spendingIds,
			incomeCandidates,
			billCandidates,
			trackedBillIds,
			toggleIncomeSource,
			toggleBill,
			toggleAccount,
			toggleSpendingAccount,
			incomeScheduleIds,
		},
	} = draft;
	return (
		<form
			id={formId}
			aria-labelledby={`${fieldId}-budget`}
			className="grid content-start gap-3"
			onSubmit={(event) => {
				event.preventDefault();
				void save();
			}}
		>
			{saveFailed && (
				<FieldError>
					Changes were not saved. Review the values and try again.
				</FieldError>
			)}
			<FieldSet>
				<FieldLegend
					id={`${fieldId}-budget`}
					variant="label"
					className="sr-only"
				>
					{labels.settings}
				</FieldLegend>
				{SAFE_SPENDING_NUMERIC_FIELDS.map(
					({ key, label, min, step, ...limits }) => {
						const id = `${fieldId}-${key}`;
						const dirty = dirtyNumericFields[key];
						return (
							<Field key={key}>
								<div className="flex items-center justify-between gap-2">
									<Label htmlFor={id}>{label}</Label>
									{dirty && (
										<Badge id={`${id}-unsaved`} variant="warning">
											Unsaved
										</Badge>
									)}
								</div>
								<Input
									id={id}
									name={key}
									type="number"
									min={min}
									step={step}
									{...limits}
									required
									disabled={disabled}
									aria-describedby={dirty ? `${id}-unsaved` : undefined}
									value={numericInputs[key]}
									onChange={(event) => setNumericValue(key, event.target.value)}
									className={
										dirty ? "border-warning-border bg-warning-bg" : undefined
									}
								/>
							</Field>
						);
					},
				)}
				<p className="m-0 text-sm leading-relaxed text-muted-foreground">
					{monthlySavingsGoal === undefined
						? "Monthly savings goal, split across each month's paychecks. "
						: `Monthly savings goal ${exactMoney(monthlySavingsGoal)}, split across each month's paychecks. `}
					<Link
						to="/sources"
						hash="about-you"
						className="font-medium text-primary underline underline-offset-4"
					>
						Update in About you
					</Link>
				</p>
			</FieldSet>
			<p className="m-0 text-sm leading-relaxed text-muted-foreground">
				{labels.automaticFollows}
			</p>
			<FieldSet>
				<FieldLegend variant="label">{labels.cashAccounts}</FieldLegend>
				<div className="flex flex-wrap gap-2">
					{spendableAccounts.map((account) => (
						<AccountToggle
							key={account.id}
							account={account}
							checked={spendingIds.includes(account.id)}
							disabled={disabled}
							dirty={dirtySpendingIds.has(account.id)}
							onToggle={() => toggleSpendingAccount(account.id)}
						/>
					))}
				</div>
			</FieldSet>
			<FieldSet>
				<FieldLegend variant="label">Tracked cards</FieldLegend>
				<div className="flex flex-wrap gap-2">
					{cards.map((account) => (
						<AccountToggle
							key={account.id}
							account={account}
							checked={trackedIds.includes(account.id)}
							disabled={disabled}
							dirty={dirtyTrackedIds.has(account.id)}
							onToggle={() => toggleAccount(account.id)}
						/>
					))}
				</div>
			</FieldSet>
			<FieldSet>
				<FieldLegend variant="label">Recurring income sources</FieldLegend>
				{incomeCandidates.length ? (
					<div className="flex flex-wrap gap-2">
						{incomeCandidates.map((source) => (
							<TogglePill
								key={source.id}
								name={source.name}
								detail={
									literalAmountOf(source.amount) === null
										? "Calculated amount"
										: exactMoney(literalAmountOf(source.amount)!)
								}
								checked={incomeScheduleIds.includes(source.id)}
								disabled={disabled}
								dirty={dirtyIncomeIds.has(source.id)}
								onToggle={() => toggleIncomeSource(source.id)}
							/>
						))}
					</div>
				) : (
					<p className="text-sm leading-relaxed text-muted-foreground">
						No recurring income sources found for the selected cash accounts.
					</p>
				)}
			</FieldSet>
			<FieldSet>
				<FieldLegend variant="label">Included bills</FieldLegend>
				{billCandidates.length ? (
					<div className="flex flex-wrap gap-2">
						{billCandidates.map((bill) => (
							<TogglePill
								key={bill.id}
								name={bill.name}
								detail={
									bill.amount === null
										? "Calculated amount"
										: exactMoney(bill.amount)
								}
								checked={trackedBillIds.includes(bill.id)}
								disabled={disabled}
								dirty={dirtyBillIds.has(bill.id)}
								onToggle={() => toggleBill(bill.id)}
							/>
						))}
					</div>
				) : (
					<p className="text-sm leading-relaxed text-muted-foreground">
						No recurring bills found for the selected cash accounts.
					</p>
				)}
			</FieldSet>
		</form>
	);
}
