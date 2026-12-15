import { AlertCircle, CalendarDays, TriangleAlert } from "lucide-react";
import { Fragment } from "react";
import { SegmentedBar } from "../SegmentedBar.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert.tsx";
import {
	Item,
	ItemContent,
	ItemDescription,
	ItemGroup,
	ItemMedia,
	ItemSeparator,
	ItemTitle,
} from "@/components/ui/item.tsx";
import { Dialog } from "@/components/ui/dialog.tsx";
import { WideDialogContent } from "@/components/ui/wide-dialog-content.tsx";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group.tsx";
import { dateLabel, money } from "../../domain/format.ts";
import {
	orderedFundingGaps,
	summarizeFundingGap,
	type FundingGap,
} from "../../domain/fundingGaps.ts";
import { fundingLabels } from "../../domain/fundingTerminology.ts";
import { BalancePathChart } from "./BalancePathChart.tsx";
import { FundingTransactionIcon } from "./FundingTransactionIcon.tsx";

export function FundingGapsModal({
	gaps,
	selectedId,
	onSelect,
	onClose,
}: {
	gaps: FundingGap[];
	selectedId: string;
	onSelect: (id: string) => void;
	onClose: () => void;
}) {
	const sorted = orderedFundingGaps(gaps);
	const gap = sorted.find((item) => item.id === selectedId) ?? sorted[0];
	if (!gap) return null;
	const summary = summarizeFundingGap(gap);
	const index = sorted.findIndex((item) => item.id === gap.id);
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
		>
			<WideDialogContent
				eyebrow={`Gap ${index + 1} of ${sorted.length} · ${dateLabel(gap.date, true)}`}
				title={fundingLabels.detail}
			>
				<ToggleGroup
					aria-label="Choose projected funding gap"
					value={[gap.id]}
					onValueChange={(next) => {
						const nextValue = next.find((candidate) => candidate !== gap.id);
						if (nextValue !== undefined) onSelect(nextValue);
					}}
				>
					{sorted.map((item) => (
						<ToggleGroupItem
							key={item.id}
							type="button"
							value={item.id}
							aria-label={dateLabel(item.date, true)}
						>
							{dateLabel(item.date)}
						</ToggleGroupItem>
					))}
				</ToggleGroup>
				<div className="flex items-center justify-between gap-4">
					<div>
						<h2>{gap.name}</h2>
						<p className="mt-1 py-1 text-xs leading-relaxed text-muted-foreground">
							{gap.fundingAccount.name} · Not executed — the payment has not
							posted. The red vector shows what would happen if forced.
						</p>
					</div>
					<Badge variant="warning">Unfunded</Badge>
				</div>
				<SegmentedBar
					caption={`Available ${money(summary.available)} of ${money(gap.requiredAmount)} required`}
					ariaLabel={`Payment coverage: ${Math.round(summary.coveragePercent)} percent covered, ${money(summary.shortfall)} short`}
					segments={[
						{
							label: "Covered",
							amount: summary.coveredAmount,
							pattern: "solid",
							tone: "sage",
						},
						{
							label: "Missing",
							amount: summary.shortfall,
							pattern: "hatch",
							tone: "tan",
						},
					]}
				/>
				<p className="py-2 text-sm leading-relaxed text-muted-foreground">
					<AlertCircle
						size={13}
						aria-hidden="true"
						className="inline align-middle"
					/>{" "}
					{money(summary.shortfall)} short · Available{" "}
					{money(summary.available)} · Required {money(gap.requiredAmount)}
				</p>
				<BalancePathChart gap={gap} />
				<div className="my-4 grid grid-cols-3 gap-3">
					<Item variant="muted">
						<ItemContent>
							<ItemDescription>Opening</ItemDescription>
							<ItemTitle className="tabular-nums">
								{money(gap.openingBalance)}
							</ItemTitle>
						</ItemContent>
					</Item>
					<Item variant="muted">
						<ItemContent>
							<ItemDescription>Money in</ItemDescription>
							<ItemTitle className="tabular-nums">
								+{money(summary.moneyIn)}
							</ItemTitle>
						</ItemContent>
					</Item>
					<Item variant="muted">
						<ItemContent>
							<ItemDescription>Money out</ItemDescription>
							<ItemTitle className="tabular-nums">
								−{money(summary.moneyOut)}
							</ItemTitle>
						</ItemContent>
					</Item>
				</div>
				<h3 className="mt-4 mb-1">Before the payment</h3>
				<p className="text-sm leading-relaxed text-muted-foreground">
					Opening balance {money(gap.openingBalance)} on{" "}
					{dateLabel(gap.windowStartDate, true)} · {summary.rows.length}{" "}
					transactions in execution order · Later deposits excluded
				</p>
				<ItemGroup className="mt-3 mb-0 gap-0">
					{summary.rows.map((row, index) => (
						<Fragment key={row.id}>
							{index > 0 && <ItemSeparator />}
							<Item className="gap-3 text-xs">
								<ItemMedia>
									<FundingTransactionIcon kind={row.kind} />
								</ItemMedia>
								<ItemContent>
									<span>{row.name}</span>
									<ItemDescription>
										{dateLabel(row.date, true)}
										{row.counterpartAccountName
											? ` · ${row.counterpartAccountName}`
											: ""}
									</ItemDescription>
								</ItemContent>
								<ItemContent className="items-end text-right tabular-nums">
									<span>
										{row.amount >= 0 ? "+" : "−"}
										{money(Math.abs(row.amount))}
									</span>
									<ItemDescription>→ {money(row.balanceAfter)}</ItemDescription>
								</ItemContent>
							</Item>
						</Fragment>
					))}
				</ItemGroup>
				<Alert variant="warning" className="mt-3">
					<TriangleAlert size={18} aria-hidden="true" />
					<AlertTitle className="flex flex-wrap items-baseline justify-between gap-x-3 text-xs">
						<span>{gap.name}</span>
						<span className="tabular-nums">−{money(gap.requiredAmount)}</span>
					</AlertTitle>
					<AlertDescription className="flex flex-wrap items-baseline justify-between gap-x-3 text-xs">
						<span>{dateLabel(gap.date, true)} · Not executed</span>
						<span className="tabular-nums">{money(summary.shortfall)} gap</span>
					</AlertDescription>
				</Alert>
				<p className="pt-3 text-sm leading-relaxed text-muted-foreground">
					<CalendarDays
						size={13}
						aria-hidden="true"
						className="inline align-middle"
					/>{" "}
					Projected schedule · Local {gap.fundingAccount.name} cash flow only —
					transfers are not income or expenses.
				</p>
			</WideDialogContent>
		</Dialog>
	);
}

export type { FundingGap };
