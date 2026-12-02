import type { ReactNode } from "react";
import { BusinessLogo } from "../BusinessLogo.tsx";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/lib/utils.ts";
import { TableCell, TableHead, TableRow } from "@/components/ui/table.tsx";
import {
	transactionIconStyles,
	transactionCellStyles,
	transactionRowStyles,
	transactionShortfallRowStyles,
	type TransactionTone,
} from "./activityStyles.ts";

export type TransactionItemSlots = {
	subtitle?: ReactNode;
	mobile?: ReactNode;
	badges?: ReactNode;
};

type TransactionItemRowBaseProps = {
	date: ReactNode;
	icon: ReactNode;
	/** Recognized personal-transaction mark; omitted rows keep their generic icon. */
	businessKey?: string;
	tone: TransactionTone;
	title: string;
	amount: ReactNode;
	dimmed?: boolean;
	divider?: { tone: "warning" | "danger"; label?: string };
	shortfall?: boolean;
	slots?: TransactionItemSlots;
};

export type TransactionItemRowProps = TransactionItemRowBaseProps &
	(
		| {
				/** Static records have no action or interaction state. */
				readOnly: true;
				actionLabel?: never;
				onSelect?: never;
				selectDisabled?: never;
		  }
		| {
				/** Interactive rows always expose an accessible action. */
				readOnly?: false;
				actionLabel: string;
				onSelect: () => void;
				selectDisabled?: boolean;
		  }
	);

/**
 * Single visual transaction row. Domain mapping stays with the callers
 * (saved definitions vs projected occurrences); this owns only the shared
 * table layout, class names, and interaction shape.
 *
 * Read-only records (such as derived statements) use the same layout and
 * styling but render no button, because there is nothing to open.
 *
 * The row header (th scope="row") holds no button; the open action is the
 * single button in the date cell, keyboard-activatable, keeping the
 * accessible name, click target, and icon geometry.
 */
export function TransactionItemRow(props: TransactionItemRowProps) {
	const {
		date,
		icon,
		businessKey,
		tone,
		title,
		amount,
		dimmed = false,
		divider,
		shortfall,
		slots,
	} = props;
	const nameContent = (
		<>
			<BusinessLogo
				data-transaction-icon
				className={transactionIconStyles({ tone })}
				businessKey={businessKey}
				fallback={icon}
				size={16}
				onLightSurface
			/>
			<span className="flex min-w-0 flex-1 flex-col gap-1">
				<strong
					title={title}
					className="block min-w-0 truncate text-xs font-semibold"
				>
					{title}
				</strong>
				{slots?.subtitle && (
					<span className="block min-w-0 truncate text-xs text-muted-foreground sm:max-w-[32ch]">
						{slots.subtitle}
					</span>
				)}
				{slots?.mobile && (
					<span
						data-transaction-mobile
						className="hidden min-w-0 whitespace-normal break-words text-xs text-muted-foreground max-sm:block"
					>
						{slots.mobile}
					</span>
				)}
				{slots?.badges && (
					<span className="flex flex-wrap gap-1">{slots.badges}</span>
				)}
			</span>
		</>
	);
	// One accessible open action shared by the whole row. The button lives in
	// the existing date cell (never inside the row header) and stretches its
	// hit area over the row with ::after, anchored to the relatively
	// positioned row. It stays statically positioned so that anchor holds and
	// suppresses the base button's press translate, which would otherwise
	// become its containing block and collapse the stretched area. Cell
	// content sits below that area; genuinely interactive descendants in any
	// cell are lifted above it (the open button is excluded) so they keep
	// their own clicks. Read-only rows render no action and no stretched
	// area. Below the sm breakpoint the date text is hidden, the date cell
	// collapses, and the same button covers the row directly.
	const RAISE_INTERACTIVE =
		"[&_a]:relative [&_a]:z-10 [&_button:not([data-row-open])]:relative [&_button:not([data-row-open])]:z-10 [&_input]:relative [&_input]:z-10 [&_select]:relative [&_select]:z-10 [&_textarea]:relative [&_textarea]:z-10 [&_summary]:relative [&_summary]:z-10 [&_label]:relative [&_label]:z-10 [&_[role=button]:not([data-row-open])]:relative [&_[role=button]:not([data-row-open])]:z-10 [&_[role=checkbox]]:relative [&_[role=checkbox]]:z-10 [&_[role=combobox]]:relative [&_[role=combobox]]:z-10 [&_[role=link]]:relative [&_[role=link]]:z-10 [&_[role=listbox]]:relative [&_[role=listbox]]:z-10 [&_[role=menu]]:relative [&_[role=menu]]:z-10 [&_[role=menubar]]:relative [&_[role=menubar]]:z-10 [&_[role=menuitem]]:relative [&_[role=menuitem]]:z-10 [&_[role=menuitemcheckbox]]:relative [&_[role=menuitemcheckbox]]:z-10 [&_[role=menuitemradio]]:relative [&_[role=menuitemradio]]:z-10 [&_[role=option]]:relative [&_[role=option]]:z-10 [&_[role=radio]]:relative [&_[role=radio]]:z-10 [&_[role=searchbox]]:relative [&_[role=searchbox]]:z-10 [&_[role=slider]]:relative [&_[role=slider]]:z-10 [&_[role=spinbutton]]:relative [&_[role=spinbutton]]:z-10 [&_[role=switch]]:relative [&_[role=switch]]:z-10 [&_[role=tab]]:relative [&_[role=tab]]:z-10 [&_[role=textbox]]:relative [&_[role=textbox]]:z-10 [&_[role=treeitem]]:relative [&_[role=treeitem]]:z-10 [&_[tabindex]:not([data-row-open])]:relative [&_[tabindex]:not([data-row-open])]:z-10";
	return (
		<TableRow
			className={cn(
				transactionRowStyles({ dimmed, divider: divider?.tone }),
				"relative",
				divider?.label && "relative border-b-0",
				shortfall && transactionShortfallRowStyles(),
				RAISE_INTERACTIVE,
			)}
		>
			<TableCell
				className={cn(
					transactionCellStyles({ column: "date" }),
					"max-sm:w-0 max-sm:p-0",
				)}
			>
				{props.readOnly ? (
					<span className="max-sm:hidden">{date}</span>
				) : (
					<Button
						type="button"
						variant="ghost"
						data-row-open
						className="h-auto w-full justify-start rounded-[inherit] p-0 text-xs font-normal text-muted-foreground has-disabled:opacity-60 active:translate-none! after:absolute after:inset-0 after:z-1 max-sm:absolute max-sm:inset-0"
						aria-label={props.actionLabel}
						title={title}
						onClick={props.onSelect}
						disabled={props.selectDisabled}
					>
						<span className="max-sm:hidden">{date}</span>
					</Button>
				)}
			</TableCell>
			<TableHead
				scope="row"
				className={transactionCellStyles({ column: "name" })}
			>
				<div className="flex w-full items-center gap-3 px-2 py-1 text-left max-sm:gap-2 max-sm:px-0">
					{nameContent}
				</div>
			</TableHead>
			<TableCell className={transactionCellStyles({ column: "amount" })}>
				<span className="flex flex-col items-end gap-0.5">{amount}</span>
				{divider?.label && (
					<span
						data-spending-divider={divider.tone}
						className="pointer-events-none absolute inset-x-0 bottom-0 z-10 flex translate-y-1/2 items-center gap-3"
					>
						<span
							aria-hidden="true"
							className={cn(
								"flex-1 border-t-2",
								divider.tone === "danger"
									? "border-danger-text"
									: "[border-top-style:dashed] border-warning-text",
							)}
						/>
						<span
							className={cn(
								"text-xs font-semibold whitespace-nowrap",
								divider.tone === "danger"
									? "text-danger-text"
									: "text-warning-text",
							)}
						>
							{divider.label}
						</span>
						<span
							aria-hidden="true"
							className={cn(
								"flex-1 border-t-2",
								divider.tone === "danger"
									? "border-danger-text"
									: "[border-top-style:dashed] border-warning-text",
							)}
						/>
					</span>
				)}
			</TableCell>
		</TableRow>
	);
}
