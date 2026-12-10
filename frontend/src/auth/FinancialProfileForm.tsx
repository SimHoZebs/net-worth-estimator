import { useId, useState } from "react";
import { Button } from "@/components/ui/button.tsx";
import { Field, FieldDescription, FieldError } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import type {
	FinancialProfile,
	FinancialProfileView,
	LikelyIncome,
	ProfileCity,
} from "@/api/contracts.ts";
import type { Session } from "./sessionContext.ts";
import { CityCombobox, formatCity } from "./CityCombobox.tsx";

interface Draft {
	source: FinancialProfile;
	city: ProfileCity | null;
	cityText: string;
	monthlyText: string;
	incomeText: string;
}

function draftFromProfile(profile: FinancialProfile): Draft {
	return {
		source: profile,
		city: profile.city,
		cityText: profile.city ? formatCity(profile.city) : "",
		monthlyText: String(profile.monthlySavingsGoal),
		incomeText:
			profile.statedAnnualIncome === null
				? ""
				: String(profile.statedAnnualIncome),
	};
}

function formatEstimatedIncome(income: LikelyIncome): string {
	const rounded = Math.round(income.annualEstimate);
	try {
		return new Intl.NumberFormat("en-US", {
			style: "currency",
			currency: income.currency,
			maximumFractionDigits: 0,
		}).format(rounded);
	} catch {
		return `$${rounded.toLocaleString("en-US")}`;
	}
}

function unavailableText(view: FinancialProfileView): string {
	return view.likelyIncomeUnavailable === "mixed-currencies"
		? "Income is in several currencies, so it can't be ranked."
		: "Connect a bank and sync to estimate your income.";
}

/**
 * Shared "About you" form for the Account page and onboarding: current city,
 * monthly savings goal, stated annual income, and the server-derived likely
 * income line. Callers own saving and feedback; this form owns the draft and
 * its validation. An empty stated income means "not set".
 */
export function FinancialProfileForm({
	view,
	session,
	saving = false,
	submitLabel,
	onSubmit,
	onSkip,
	actionsPlacement = "inline",
}: {
	view: FinancialProfileView;
	session?: Session | null;
	saving?: boolean;
	submitLabel: string;
	onSubmit: (profile: FinancialProfile) => Promise<void>;
	onSkip?: () => Promise<void> | void;
	/** Keep actions at the end in a sticky bottom bar inside normal page flow. */
	actionsPlacement?: "inline" | "sticky-footer";
}) {
	const uid = useId();
	const cityId = `${uid}-city`;
	const monthlyId = `${uid}-monthly-savings-goal`;
	const incomeId = `${uid}-stated-annual-income`;
	const source = view.profile;
	const [draft, setDraft] = useState<Draft | null>(null);
	const effective = draft?.source === source ? draft : draftFromProfile(source);
	const [errors, setErrors] = useState<{
		city?: string;
		monthly?: string;
		income?: string;
		form?: string;
	}>({});
	const [skipping, setSkipping] = useState(false);

	function update(patch: Partial<Draft>) {
		// Functional merge: one event can patch the city and its text in two
		// calls (select, then retype), and the second must not clobber the first.
		setDraft((previous) => {
			const base =
				previous?.source === source ? previous : draftFromProfile(source);
			return { ...base, ...patch, source };
		});
		if (patch.cityText !== undefined || patch.city !== undefined)
			setErrors((previous) => ({ ...previous, city: undefined }));
		if (patch.monthlyText !== undefined)
			setErrors((previous) => ({ ...previous, monthly: undefined }));
		if (patch.incomeText !== undefined)
			setErrors((previous) => ({ ...previous, income: undefined }));
	}

	async function handleSubmit(event: React.FormEvent) {
		event.preventDefault();
		const monthlyRaw = effective.monthlyText.trim();
		const monthly = monthlyRaw === "" ? Number.NaN : Number(monthlyRaw);
		const incomeRaw = effective.incomeText.trim();
		const income = incomeRaw === "" ? null : Number(incomeRaw);
		const nextErrors: typeof errors = {};
		if (effective.cityText.trim() !== "" && effective.city === null)
			nextErrors.city = "Choose a city from the list, or clear the search.";
		if (!Number.isFinite(monthly) || monthly < 0)
			nextErrors.monthly = "Enter a monthly savings goal of $0 or more.";
		if (income !== null && (!Number.isFinite(income) || income < 0))
			nextErrors.income =
				"Enter an annual income of $0 or more, or leave this blank.";
		setErrors(nextErrors);
		if (Object.keys(nextErrors).length > 0) return;
		try {
			await onSubmit({
				city: effective.city,
				monthlySavingsGoal: monthly,
				statedAnnualIncome: income,
				onboardedAt: source.onboardedAt,
			});
		} catch (cause) {
			setErrors({
				form:
					cause instanceof Error
						? cause.message
						: "Your profile could not be saved.",
			});
		}
	}

	async function handleSkip() {
		if (!onSkip) return;
		setSkipping(true);
		setErrors((previous) => ({ ...previous, form: undefined }));
		try {
			await onSkip();
		} catch (cause) {
			setErrors((previous) => ({
				...previous,
				form:
					cause instanceof Error
						? cause.message
						: "Your profile could not be saved.",
			}));
		} finally {
			setSkipping(false);
		}
	}

	function useLikelyIncome() {
		if (!view.likelyIncome) return;
		update({
			incomeText: String(Math.round(view.likelyIncome.annualEstimate)),
		});
	}

	const busy = saving || skipping;
	const actions = (
		<>
			<Button type="submit" disabled={busy}>
				{saving ? "Saving…" : submitLabel}
			</Button>
			{onSkip && (
				<Button
					type="button"
					variant="secondary"
					disabled={busy}
					onClick={() => void handleSkip()}
				>
					{skipping ? "Skipping…" : "Skip"}
				</Button>
			)}
		</>
	);
	return (
		<form onSubmit={handleSubmit} className="grid gap-3" noValidate>
			{errors.form && <FieldError>{errors.form}</FieldError>}
			<Field>
				<Label htmlFor={cityId}>Current city</Label>
				<CityCombobox
					id={cityId}
					text={effective.cityText}
					selected={effective.city}
					disabled={busy}
					session={session}
					onTextChange={(cityText) => update({ cityText })}
					onSelect={(city) => update({ city })}
				/>
				<FieldError>{errors.city}</FieldError>
				<FieldDescription>
					City data ©{" "}
					<a
						href="https://www.geonames.org"
						target="_blank"
						rel="noopener noreferrer"
					>
						GeoNames (CC BY 4.0)
					</a>
				</FieldDescription>
			</Field>
			<Field>
				<Label htmlFor={monthlyId}>Monthly savings goal ($)</Label>
				<Input
					id={monthlyId}
					type="number"
					min={0}
					step={0.01}
					inputMode="decimal"
					disabled={busy}
					aria-invalid={errors.monthly ? true : undefined}
					aria-describedby={errors.monthly ? `${monthlyId}-error` : undefined}
					value={effective.monthlyText}
					onChange={(event) => update({ monthlyText: event.target.value })}
				/>
				{errors.monthly && (
					<FieldError id={`${monthlyId}-error`}>{errors.monthly}</FieldError>
				)}
			</Field>
			<Field>
				<Label htmlFor={incomeId}>Stated annual income ($)</Label>
				<Input
					id={incomeId}
					type="number"
					min={0}
					step={0.01}
					inputMode="decimal"
					placeholder="Leave blank if not set"
					disabled={busy}
					aria-invalid={errors.income ? true : undefined}
					aria-describedby={errors.income ? `${incomeId}-error` : undefined}
					value={effective.incomeText}
					onChange={(event) => update({ incomeText: event.target.value })}
				/>
				{errors.income && (
					<FieldError id={`${incomeId}-error`}>{errors.income}</FieldError>
				)}
			</Field>
			{view.likelyIncome ? (
				<div className="flex flex-wrap items-center gap-2">
					<p className="m-0 text-sm text-muted-foreground">
						Likely income: about {formatEstimatedIncome(view.likelyIncome)} a
						year from {view.likelyIncome.merchant}, {view.likelyIncome.cadence}
					</p>
					<Button
						type="button"
						variant="link"
						size="sm"
						disabled={busy}
						onClick={useLikelyIncome}
					>
						Use this
					</Button>
				</div>
			) : (
				<p className="m-0 text-sm text-muted-foreground">
					{unavailableText(view)}
				</p>
			)}
			{actionsPlacement === "sticky-footer" ? (
				<footer className="sticky bottom-0 z-10 mt-3 flex flex-wrap items-center justify-end gap-2 border-t border-border bg-background py-3">
					{actions}
				</footer>
			) : (
				<div className="flex flex-wrap items-center gap-2">{actions}</div>
			)}
		</form>
	);
}
