import { ChevronRight } from "lucide-react";
import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import type { SafeSpendingCash } from "@/api/generated/model/safeSpendingCash.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SegmentedBar, type BarSegment } from "@/components/SegmentedBar.tsx";
import { buttonVariants } from "@/components/ui/control-styles.ts";
import { cn } from "@/lib/utils.ts";
import type { Account } from "@/domain/model.ts";
import { exactMoney, isIsoDate } from "@/domain/format.ts";
import { amountText } from "./amountText.ts";
import { budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
import { PaycheckBills } from "./PaycheckBills.tsx";
import { PaycheckSection } from "./PaycheckSection.tsx";
import {
	dueBeforePaycheckLabel,
	SAFE_SPENDING_LABELS as labels,
} from "./safeSpendingLabels.ts";

/**
 * First day of the month after `cashAsOf` (UTC YYYY-MM-DD): itemized bill
 * rows dated on or after it are hidden. Undefined when `cashAsOf` is
 * missing or unparseable, disabling the cutoff. Pure calendar arithmetic;
 * hidden rows stay counted in Bills paid / Bills scheduled totals.
 */
function firstOfNextMonth(
	cashAsOf: string | null | undefined,
): string | undefined {
	if (cashAsOf == null || !isIsoDate(cashAsOf)) return undefined;
	const year = Number(cashAsOf.slice(0, 4));
	const month = Number(cashAsOf.slice(5, 7));
	if (month === 12) return `${String(year + 1).padStart(4, "0")}-01-01`;
	return `${cashAsOf.slice(0, 4)}-${String(month + 1).padStart(2, "0")}-01`;
}

function cashEvidenceText(summary: SafeSpendingSummary): string {
	if (summary.reasons?.includes("cash-baseline-missing"))
		return "Cash balance missing";
	return labels.unavailable;
}

/** `Cash $X · Today's paycheck $Y` cash-pool line; today's paycheck only when one lands today. */
function cashPoolCaption(cash: SafeSpendingCash): string {
	const parts = [`${labels.cash} ${amountText(cash.available)}`];
	if (cash.paycheckToday != null)
		parts.push(`${labels.todaysPaycheck} ${amountText(cash.paycheckToday)}`);
	return parts.join(" · ");
}

export function SafeSpendingBudget({
	summary,
	accounts,
}: {
	summary: SafeSpendingSummary;
	accounts: Account[];
}) {
	const { cash, forecastCashRoom } = summary;
	const nextPaycheckLabel = budgetDate(cash.nextPaycheck);
	const paychecks = summary.paychecks ?? [];
	const cardOrder = summary.effectiveCardAccountIds ?? [];
	// The reserve block names the latest received paycheck. The bar splits
	// cash now into the served amount due before the next paycheck (unpaid
	// bills, card payoffs and placed purchases) and spare cash. Card
	// statements stay out of this block; card spending lives in the paycheck
	// section below. Spare cash is never added to left for card spending.
	const receivedPaycheck =
		paychecks.filter((paycheck) => paycheck.received).at(-1) ?? null;
	// Itemized bill rows show only for bills dated before the first day of
	// the month after the cash cut; later rows hide but stay counted in
	// Bills paid / Bills scheduled. Unknown or unparseable cashAsOf shows
	// every row. Totals are never filtered.
	const billsVisibleBefore = firstOfNextMonth(summary.cashAsOf);
	const dueBefore = cash.dueBeforeNextPaycheck;
	const spare = cash.spare;
	// The bar splits cash now into due + spare; it draws only when every
	// share is known and nonnegative, otherwise the text caption remains.
	let cashBar: ReactNode = null;
	if (
		cash.available != null &&
		dueBefore != null &&
		spare != null &&
		spare >= 0 &&
		dueBefore >= 0
	) {
		const dueLabel = dueBeforePaycheckLabel(nextPaycheckLabel);
		// Bills read as stripes, reserves as dots; tones match paycheckBudgetGraph.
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
				testId: "spare-cash-reserve",
			},
		];
		cashBar = (
			<div data-testid="spare-cash-graph">
				<SegmentedBar
					caption={cashPoolCaption(cash)}
					formatAmount={exactMoney}
					ariaLabel={`${cashPoolCaption(cash)}. ${dueLabel} ${exactMoney(dueBefore)}. ${labels.spareCash} ${exactMoney(spare)}.`}
					segments={segments}
				/>
			</div>
		);
	}
	// The card shows one paycheck at a time: the first not yet received, or
	// the last published one when all are received. The selection tracks the
	// paycheck date, so a refetch keeps the same paycheck when it still
	// exists and otherwise falls back to the default.
	const defaultDate =
		paychecks.find((paycheck) => !paycheck.received)?.date ??
		paychecks.at(-1)?.date ??
		null;
	const [selectedDate, setSelectedDate] = useState<string | null>(null);
	const activeDate =
		selectedDate != null &&
		paychecks.some((paycheck) => paycheck.date === selectedDate)
			? selectedDate
			: defaultDate;
	const activeIndex = paychecks.findIndex(
		(paycheck) => paycheck.date === activeDate,
	);
	const selected = activeIndex >= 0 ? paychecks[activeIndex]! : null;
	// A small link to the Planned purchases page when the shown paycheck
	// carries purchase draws.
	const hasPurchaseDraws = (selected?.purchases?.length ?? 0) > 0;
	return (
		<div className="grid min-w-0 gap-4">
			<section aria-label={labels.spareCash} className="grid gap-2">
				<dl className="m-0 grid text-sm">
					<BudgetMetric
						primary
						label={labels.spareCash}
						value={cash.spare}
						testId="spare-cash"
						missingText={cashEvidenceText(summary)}
						describeShortfall={(amount) => `Short by ${amount}`}
					/>
				</dl>
				{receivedPaycheck != null && (
					<p className="m-0 text-xs text-muted-foreground">
						{labels.fromThe}{" "}
						<time dateTime={receivedPaycheck.date}>
							{budgetDate(receivedPaycheck.date) ?? receivedPaycheck.date}
						</time>{" "}
						{labels.paycheck}
					</p>
				)}
				{cashBar ?? (
					<p className="m-0 text-xs text-muted-foreground">
						{labels.cash} {amountText(cash.available)}
						{cash.paycheckToday != null && (
							<>
								{" "}
								· {labels.todaysPaycheck} {amountText(cash.paycheckToday)}
							</>
						)}{" "}
						· {labels.dueBeforeThe}{" "}
						{nextPaycheckLabel ? (
							<>
								<time dateTime={cash.nextPaycheck ?? undefined}>
									{nextPaycheckLabel}
								</time>{" "}
								{labels.paycheck}
							</>
						) : (
							labels.nextPaycheck
						)}{" "}
						{amountText(cash.dueBeforeNextPaycheck)}
					</p>
				)}
				{forecastCashRoom != null &&
					forecastCashRoom < 0 &&
					(cash.spare == null || forecastCashRoom < cash.spare) && (
						<p className="m-0 text-xs font-medium text-danger-text">
							{cash.spare == null ? (
								<>
									{labels.shortBy}{" "}
									{amountText(-forecastCashRoom, labels.unavailable)} before a
									scheduled payment
								</>
							) : (
								<>
									Drops to −{amountText(-forecastCashRoom, labels.unavailable)}{" "}
									before a later payment
								</>
							)}
						</p>
					)}
			</section>
			{selected != null && (
				<PaycheckSection
					paycheck={selected}
					accounts={accounts}
					cardOrder={cardOrder}
					purchaseMode="aggregate"
					billsVisibleBefore={billsVisibleBefore}
					navigation={{
						onPrevious: () => setSelectedDate(paychecks[activeIndex - 1]!.date),
						onNext: () => setSelectedDate(paychecks[activeIndex + 1]!.date),
						previousDisabled: activeIndex <= 0,
						nextDisabled:
							activeIndex < 0 || activeIndex >= paychecks.length - 1,
					}}
				/>
			)}
			{/* The paycheck section already lists these bills when it shows the same paycheck. */}
			{receivedPaycheck != null && receivedPaycheck.date !== selected?.date && (
				<PaycheckBills
					bills={receivedPaycheck.bills ?? []}
					visibleBefore={billsVisibleBefore}
				/>
			)}
			{hasPurchaseDraws && (
				<Link
					to="/purchases"
					className={cn(
						buttonVariants({ variant: "link" }),
						"justify-start gap-1 p-0 text-sm",
					)}
				>
					{labels.plannedPurchases}
					<ChevronRight size={14} aria-hidden="true" />
				</Link>
			)}
		</div>
	);
}
