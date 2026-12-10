import { useId } from "react";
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
}: {
	label: string;
	value: number | null | undefined;
	testId?: string;
	describeShortfall?: (amount: string) => string;
	showPlus?: boolean;
	missingText?: string;
	stacked?: boolean;
	primary?: boolean;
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
			{/* overflow-wrap:anywhere matches the value side: a spaceless
			    label token must break instead of widening the sheet. */}
			<dt
				className={cn(
					"min-w-0 [overflow-wrap:anywhere]",
					primary ? "font-medium" : "text-muted-foreground",
				)}
			>
				{label}
			</dt>
			<dd
				className={cn(
					"m-0 min-w-0 font-medium [overflow-wrap:anywhere]",
					primary && "text-xl font-semibold",
				)}
			>
				<BudgetAmount
					value={value}
					testId={testId}
					describeShortfall={describeShortfall}
					showPlus={showPlus}
					missingText={missingText}
				/>
			</dd>
		</div>
	);
}

export interface BudgetColumn {
	label: string;
	value: number | null | undefined;
	testId?: string;
	/** Extra classes for the value; overrides tone defaults. */
	className?: string;
	/** Copy shown when value is null, naming why it is unknown when known. */
	missingText?: string;
}

/** Grid template per column count; Tailwind needs literal class names. */
const GRID_COLUMNS: Record<number, string> = {
	1: "grid-cols-1",
	2: "grid-cols-2",
	3: "grid-cols-3",
};

/**
 * Caption plus one side-by-side `dl` row; each column pairs its header
 * with its value in one subgrid wrapper.
 */
export function BudgetColumns({
	caption,
	columns,
}: {
	caption: string;
	columns: readonly BudgetColumn[];
}) {
	const captionId = useId();
	return (
		<div className="grid gap-1">
			<p id={captionId} className="m-0 text-sm font-medium">
				{caption}
			</p>
			<dl
				aria-labelledby={captionId}
				className={cn(
					"m-0 grid gap-x-2 gap-y-0.5 text-sm",
					GRID_COLUMNS[columns.length] ?? "grid-cols-3",
				)}
			>
				{columns.map((column) => (
					<div
						key={column.label}
						className="grid min-w-0 grid-rows-subgrid row-span-2 gap-y-0.5"
					>
						<dt className="self-end text-xs text-muted-foreground">
							{column.label}
						</dt>
						<dd className="m-0 font-medium">
							<BudgetAmount
								value={column.value}
								testId={column.testId}
								className={column.className}
								missingText={column.missingText}
							/>
						</dd>
					</div>
				))}
			</dl>
		</div>
	);
}

export function budgetDate(value: string | null | undefined): string | null {
	return value && isIsoDate(value) ? monthDay(value) : null;
}
