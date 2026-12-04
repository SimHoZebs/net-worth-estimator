import type { ComponentProps, ReactNode } from "react";
import {
	Table,
	TableBody,
	TableCaption,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table.tsx";
import { cn } from "@/lib/utils.ts";
import { transactionCellStyles } from "./activityStyles.ts";

/**
 * The single account-activity table: transaction, amount. Dates and cadences
 * live in group headers above their rows, never repeated per row. Headers
 * are opt-in and hidden by default; the sr-only caption keeps the table
 * named for assistive technology.
 *
 * Scroll ownership and keyboard panning live in the canonical Table
 * container; this composes only the activity columns, caption, and headers.
 * The mobile layout is intrinsic: the amount column shrink-wraps its content
 * and the transaction column takes the remainder, so long titles truncate
 * inside their column instead of forcing the table wider than its container.
 * Transaction rows never need horizontal scrolling.
 */
export function TransactionTable({
	caption,
	showHeaders = false,
	scrollId,
	children,
	className,
	...props
}: {
	caption: string;
	showHeaders?: boolean;
	scrollId?: string;
	children: ReactNode;
	className?: string;
} & Omit<ComponentProps<"table">, "children">) {
	return (
		<Table
			{...props}
			containerProps={{ id: scrollId, role: "region", "aria-label": caption }}
			className={cn(
				"border-t border-border table-auto sm:table-fixed",
				className,
			)}
		>
			<TableCaption className={showHeaders ? undefined : "sr-only"}>
				{caption}
			</TableCaption>
			<colgroup>
				<col />
				<col className="sm:w-36" />
			</colgroup>
			{showHeaders && (
				<TableHeader>
					<TableRow>
						<TableHead
							scope="col"
							className={transactionCellStyles({ column: "name" })}
						>
							Transaction
						</TableHead>
						<TableHead
							scope="col"
							className={transactionCellStyles({ column: "amount" })}
						>
							Amount
						</TableHead>
					</TableRow>
				</TableHeader>
			)}
			<TableBody>{children}</TableBody>
		</Table>
	);
}

/**
 * Date or cadence divider within a transaction list. One header per group
 * replaces the old per-row date column; rows beneath it share the date.
 * Date groups render a <time> element, cadence groups render plain text.
 */
export function TransactionGroupHeader({ children }: { children: ReactNode }) {
	return (
		<TableRow className="bg-muted/20 hover:bg-muted/20">
			<TableHead
				colSpan={2}
				scope="colgroup"
				className="px-0 py-1 text-xs font-semibold text-muted-foreground"
			>
				{children}
			</TableHead>
		</TableRow>
	);
}
