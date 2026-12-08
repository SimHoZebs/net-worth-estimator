import { isIsoDate, monthDay } from "@/domain/format.ts";
import { cn } from "@/lib/utils.ts";
import { amountText } from "./amountText.ts";

export function BudgetAmount({
	value,
	className,
	testId,
	describeShortfall,
	showPlus,
	missingText,
}: {
	value: number | null | undefined;
	className?: string;
	testId?: string;
	describeShortfall?: (amount: string) => string;
	showPlus?: boolean;
	missingText?: string;
}) {
	const negative = value != null && value < 0;
	const magnitude = amountText(negative ? -value : value, missingText);
	return (
		<span
			className={cn("tabular-nums", negative && "text-danger-text", className)}
			data-testid={testId}
		>
			{negative
				? (describeShortfall?.(magnitude) ?? `−${magnitude}`)
				: showPlus && value != null && value > 0
					? `+${magnitude}`
					: magnitude}
		</span>
	);
}

export function BudgetMetric({
	label,
	value,
	testId,
	describeShortfall,
	showPlus,
	missingText,
	stacked,
	primary,
	display,
}: {
	label: string;
	value: number | null | undefined;
	testId?: string;
	describeShortfall?: (amount: string) => string;
	showPlus?: boolean;
	missingText?: string;
	stacked?: boolean;
	primary?: boolean;
	display?: { text: string; className?: string };
}) {
	return (
		<div
			className={cn(
				"min-w-0 gap-y-0.5",
				stacked
					? "grid"
					: "flex flex-wrap items-baseline justify-between gap-x-3",
			)}
		>
			<dt className={primary ? "font-medium" : "text-muted-foreground"}>
				{label}
			</dt>
			<dd
				className={cn(
					"m-0 min-w-0 font-medium [overflow-wrap:anywhere]",
					primary && "text-xl font-semibold",
				)}
			>
				{display ? (
					<span
						className={cn("tabular-nums", display.className)}
						data-testid={testId}
					>
						{display.text}
					</span>
				) : (
					<BudgetAmount
						value={value}
						testId={testId}
						describeShortfall={describeShortfall}
						showPlus={showPlus}
						missingText={missingText}
					/>
				)}
			</dd>
		</div>
	);
}

export function budgetDate(value: string | null | undefined): string | null {
	return value && isIsoDate(value) ? monthDay(value) : null;
}
