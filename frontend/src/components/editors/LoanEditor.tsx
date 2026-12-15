import { useEffect, useId, useState, type FormEvent } from "react";
import { createLoan, updateLoan } from "@/api/generated/endpoints.ts";
import type { Account } from "../../domain/model.ts";
import { money, todayIso } from "../../domain/format.ts";
import {
	recurrenceFromScheduleLike,
	recurrenceSentence,
} from "../../domain/recurrence.ts";
import { useSavedAccounts } from "../../state/savedState.ts";
import {
	refreshAccounts,
	refreshTransactions,
	useSchedules,
} from "../../state/workspaceResources.ts";
import { performSave } from "../../state/workspaceWrites.ts";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { FieldError, FieldLegend, FieldSet } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import { EditorField, EditorSelect, MoneyField } from "./editorFields.tsx";
import { AccountIcon } from "../AccountIcon.tsx";
import { isGroupedDisplay } from "../../domain/accountDisplay.ts";
import { isLiability } from "../../domain/accountKinds.ts";
import type { AccountDetailEditorProps } from "./AccountEditor.tsx";
import { useSaveForm } from "./useSaveForm.ts";
import { parseUnion } from "../../domain/guards.ts";

const frequencies = [
	"daily",
	"weekly",
	"monthly",
	"quarterly",
	"annual",
] as const;

const frequencyOptions = frequencies.map((frequency) => ({
	value: frequency,
	label: frequency,
}));

type LoanEditorProps = AccountDetailEditorProps;

export function LoanEditor(props: LoanEditorProps) {
	const { item, detailState, onDetailStateChange } = props;
	const schedules = useSchedules();
	const accounts = useSavedAccounts();
	const waiting = Boolean(
		!accounts || (item && (schedules.isPending || schedules.isError)),
	);
	// No form exists while terms load, so the shared footer cannot submit.
	useEffect(() => {
		if (detailState.loading !== waiting)
			onDetailStateChange({ ...detailState, loading: waiting });
	}, [detailState, onDetailStateChange, waiting]);
	if (!accounts || (item && schedules.isPending))
		return <p role="status">Loading loan terms…</p>;
	if (item && schedules.isError)
		return <RetryAlert message="Loan terms could not be loaded." />;
	return (
		<LoanForm
			{...props}
			accounts={accounts}
			schedules={schedules.data?.schedules ?? []}
		/>
	);
}

function LoanForm({
	item,
	accounts,
	schedules,
	onSaved,
	formId,
	name,
	enabled,
	detailState,
	onDetailStateChange,
}: LoanEditorProps & {
	accounts: Account[];
	schedules: NonNullable<ReturnType<typeof useSchedules>["data"]>["schedules"];
}) {
	const charge = schedules.find(
		(s) => s.id === item?.display?.interestScheduleId,
	);
	const paymentRule = schedules.find(
		(s) => s.id === item?.display?.paymentScheduleId,
	);
	// Served loan terms are the prefill authority: rate, payment,
	// frequencies, starts, and funding come from the stored rules through
	// the server, never from re-parsing linked schedule descriptors.
	const terms = item?.loanTerms;
	const plain = !!item && !isGroupedDisplay(item);
	const interestUnsupported = !!terms && !terms.interestFrequency;
	const paymentUnsupported = !!terms && !terms.paymentFrequency;
	// A grouped loan whose stored rules the server cannot read as standard
	// loan terms serves no terms at all: say so instead of offering the
	// default monthly frequencies as if they described the stored rules.
	const termsAbsent = !!item && isGroupedDisplay(item) && !terms;
	const cadenceOf = (schedule: typeof charge) => {
		const recurrence = recurrenceFromScheduleLike(schedule);
		return recurrence && schedule
			? recurrenceSentence(recurrence, schedule.startDate)
			: null;
	};
	const principal = Math.abs(
		item?.components?.find((c) => c.role === "principal")?.balance ??
			(plain ? (item?.balance ?? 0) : 0),
	);
	const interest = Math.abs(
		item?.components?.find((c) => c.role === "interest")?.balance ?? 0,
	);
	const [today] = useState(todayIso);
	const initial = {
		principal: String(Number(principal.toFixed(2))),
		interest: String(Number(interest.toFixed(2))),
		rate: String(
			terms
				? Number((terms.annualRate * 100).toFixed(4))
				: item && !plain
					? ""
					: 0,
		),
		payment: String(
			terms
				? terms.payment
				: paymentRule
					? (paymentRule.fixedAmount ?? "")
					: item && !plain
						? ""
						: 0,
		),
		funding:
			terms?.fundingAccountId ||
			paymentRule?.sourceAccountId ||
			accounts.find((a) => a.id !== item?.id && !isLiability(a) && !a.archived)
				?.id ||
			"",
		interestFrequency: terms?.interestFrequency ?? "monthly",
		paymentFrequency: terms?.paymentFrequency ?? "monthly",
		interestStart: terms?.interestStartDate ?? charge?.startDate ?? today,
		paymentStart: terms?.paymentStartDate ?? paymentRule?.startDate ?? today,
	};
	const [baseline] = useState(initial);
	const [values, setValues] = useState(initial);
	const principalId = useId();
	const interestId = useId();
	const rateId = useId();
	const paymentId = useId();
	const fundingId = useId();
	const interestFrequencyId = useId();
	const paymentFrequencyId = useId();
	const interestStartId = useId();
	const paymentStartId = useId();
	const locked = detailState.saving || item?.readOnly;
	const change = <K extends keyof typeof values>(
		key: K,
		value: (typeof values)[K],
	) => {
		const next = { ...values, [key]: value };
		setValues(next);
		onDetailStateChange({
			...detailState,
			dirty: JSON.stringify(next) !== JSON.stringify(baseline),
		});
		setError(null);
	};
	const form = useSaveForm({
		validate: () => {
			if (isGroupedDisplay(item) && (!charge || !paymentRule))
				return "The loan's account rules are missing.";
			return null;
		},
		save: async () => {
			const body = {
				name: name.trim(),
				principal: Number(values.principal),
				accruedInterest: Number(values.interest),
				annualRate:
					values.rate === baseline.rate && terms
						? terms.annualRate
						: Number(values.rate) / 100,
				payment: Number(values.payment),
				fundingAccountId: values.funding,
				interestFrequency: values.interestFrequency,
				paymentFrequency: values.paymentFrequency,
				interestStartDate: values.interestStart,
				paymentStartDate: values.paymentStart,
				enabled,
				observedAt: Math.floor(Date.now() / 1000),
				recordBalances:
					!item ||
					values.principal !== baseline.principal ||
					values.interest !== baseline.interest,
			};
			return performSave({
				call: () => (item ? updateLoan(item.id, body) : createLoan(body)),
				refresh: async () => {
					await refreshAccounts();
					await refreshTransactions();
				},
				failureMessage: "The loan could not be saved.",
				suppressToast: true,
			});
		},
		onSaved,
		failureMessage:
			"The loan could not be saved. Your entries are preserved for retry.",
		onBusy: (busy) => onDetailStateChange({ ...detailState, saving: busy }),
	});
	const { error, setError, submit } = form;
	const submitForm = (event: FormEvent) => {
		event.preventDefault();
		if (detailState.saving || item?.readOnly) return;
		void submit();
	};

	return (
		<form id={formId} className="flex flex-col gap-5" onSubmit={submitForm}>
			<fieldset
				disabled={locked}
				className="m-0 flex flex-col gap-5 border-0 p-0"
			>
				<legend className="sr-only">Loan terms</legend>
				{termsAbsent && (
					<p role="note" className="m-0 text-sm text-muted-foreground">
						These loan terms can’t be shown as a standard schedule here. The
						stored rules keep their amounts and cadence; frequency fields stay
						unavailable for this loan.
					</p>
				)}
				<FieldSet className="grid grid-cols-2 gap-4 max-sm:grid-cols-1">
					<FieldLegend>Amount owed</FieldLegend>
					<MoneyField
						id={principalId}
						label="Principal"
						name="principal"
						required
						min="0"
						max="10000000000"
						step="0.01"
						value={values.principal}
						onChange={(e) => change("principal", e.target.value)}
						disabled={locked}
					/>
					<MoneyField
						id={interestId}
						label="Accrued interest"
						name="interest"
						required
						min="0"
						max="10000000000"
						step="0.01"
						value={values.interest}
						onChange={(e) => change("interest", e.target.value)}
						disabled={locked}
					/>
					<p className="col-span-full m-0 flex justify-between text-sm text-muted-foreground">
						Total owed{" "}
						<strong className="type-value text-foreground">
							{money(Number(values.principal) + Number(values.interest))}
						</strong>
					</p>
				</FieldSet>
				<fieldset className="m-0 grid grid-cols-2 gap-4 border-0 p-0 max-sm:grid-cols-1">
					<FieldLegend variant="label">Interest</FieldLegend>
					<EditorField label="Annual interest rate (%)" htmlFor={rateId}>
						<Input
							id={rateId}
							name="rate"
							type="number"
							required
							min="0"
							max="100"
							step="0.0001"
							value={values.rate}
							onChange={(e) => change("rate", e.target.value)}
							disabled={locked}
						/>
					</EditorField>
					<EditorField
						label="Interest charge frequency"
						htmlFor={interestFrequencyId}
					>
						<EditorSelect
							id={interestFrequencyId}
							value={values.interestFrequency}
							onValueChange={(next) => {
								const frequency = parseUnion(next, frequencies);
								if (frequency) change("interestFrequency", frequency);
							}}
							options={frequencyOptions}
							disabled={locked || interestUnsupported || termsAbsent}
						/>
					</EditorField>
					{interestUnsupported && (
						<p
							role="note"
							className="col-span-full m-0 text-sm text-muted-foreground"
						>
							Interest cadence {cadenceOf(charge) ?? "as stored"} cannot be
							expressed as a frequency here. Saving keeps its current cadence
							unchanged.
						</p>
					)}
					<EditorField label="First interest charge" htmlFor={interestStartId}>
						<Input
							id={interestStartId}
							name="interestStart"
							type="date"
							required
							value={values.interestStart}
							onChange={(e) => change("interestStart", e.target.value)}
							disabled={locked}
						/>
					</EditorField>
				</fieldset>
				<fieldset className="m-0 grid grid-cols-2 gap-4 border-0 p-0 max-sm:grid-cols-1">
					<FieldLegend variant="label">Payments</FieldLegend>
					<MoneyField
						id={paymentId}
						label="Payment amount"
						name="payment"
						required
						min="0"
						max="10000000000"
						step="0.01"
						value={values.payment}
						onChange={(e) => change("payment", e.target.value)}
						disabled={locked}
					/>
					<EditorField label="Pay from" htmlFor={fundingId}>
						<EditorSelect
							id={fundingId}
							value={values.funding}
							onValueChange={(next) => change("funding", next)}
							emptyLabel="Select funding account"
							options={accounts
								.filter(
									(a) => a.id !== item?.id && !isLiability(a) && !a.archived,
								)
								.map((a) => ({
									value: a.id,
									label: a.name,
									icon: (
										<AccountIcon account={a} size="sm" className="size-6" />
									),
								}))}
							disabled={locked}
						/>
					</EditorField>
					<EditorField label="Payment frequency" htmlFor={paymentFrequencyId}>
						<EditorSelect
							id={paymentFrequencyId}
							value={values.paymentFrequency}
							onValueChange={(next) => {
								const frequency = parseUnion(next, frequencies);
								if (frequency) change("paymentFrequency", frequency);
							}}
							options={frequencyOptions}
							disabled={locked || paymentUnsupported || termsAbsent}
						/>
					</EditorField>
					{paymentUnsupported && (
						<p
							role="note"
							className="col-span-full m-0 text-sm text-muted-foreground"
						>
							Payment cadence {cadenceOf(paymentRule) ?? "as stored"} cannot be
							expressed as a frequency here. Saving keeps its current cadence
							unchanged.
						</p>
					)}
					<EditorField label="First payment" htmlFor={paymentStartId}>
						<Input
							id={paymentStartId}
							name="paymentStart"
							type="date"
							required
							value={values.paymentStart}
							onChange={(e) => change("paymentStart", e.target.value)}
							disabled={locked}
						/>
					</EditorField>
				</fieldset>
			</fieldset>
			{error ? <FieldError>{error}</FieldError> : null}
		</form>
	);
}
