import type { ReactNode } from "react";
import { BusinessLogo } from "../BusinessLogo.tsx";
import { StretchedOpenButton } from "@/components/ui/stretched-button.tsx";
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
	badges?: ReactNode;
};

type TransactionItemRowBaseProps = {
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
	/** Leading content in the name cell before the icon, outside the stretched
	 * open button so interactive controls stay valid and raised above it. */
	leading?: ReactNode;
};

export type TransactionItemActionProps =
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
	  };

export type TransactionItemRowProps = TransactionItemRowBaseProps &
	TransactionItemActionProps;

/**
 * Single visual transaction row. Domain mapping stays with the callers
 * (saved definitions vs projected occurrences); this owns only the shared
 * table layout, class names, and interaction shape.
 *
 * Read-only records (such as derived statements) use the same layout and
 * styling but render no button, because there is nothing to open.
 *
 * Dates live in group headers above the rows, so this renders only the
 * transaction and amount cells. The open action is the single button in
 * the row header, keyboard-activatable, keeping the accessible name, click
 * target, and icon geometry. It stretches its hit area over the row with
 * ::after, anchored to the relatively positioned row.
 */
export function TransactionItemRow(props: TransactionItemRowProps) {
	const {
		icon,
		businessKey,
		tone,
		title,
		amount,
		dimmed = false,
		divider,
		shortfall,
		slots,
		leading,
	} = props;
	const nameContent = (
		<>
			<BusinessLogo
				data-transaction-icon
				fallbackClassName={transactionIconStyles({ tone })}
				businessKey={businessKey}
				fallback={icon}
				size={32}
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
				{slots?.badges && (
					<span className="flex flex-wrap gap-1">{slots.badges}</span>
				)}
			</span>
		</>
	);
	function nameCell(
		nameContent: ReactNode,
		props: TransactionItemRowProps,
		title: string,
		inFlexRow: boolean,
	): ReactNode {
		if (props.readOnly) {
			return (
				<div
					className={cn(
						"flex w-full items-center gap-3 px-2 py-1 text-left max-sm:gap-2 max-sm:px-0",
						inFlexRow && "min-w-0 flex-1",
					)}
				>
					{nameContent}
				</div>
			);
		}
		return (
			<StretchedOpenButton
				type="button"
				className={cn("has-disabled:opacity-60", inFlexRow && "min-w-0 flex-1")}
				aria-label={props.actionLabel}
				title={title}
				onClick={props.onSelect}
				disabled={props.selectDisabled}
			>
				<span className="flex w-full min-w-0 items-center gap-3 px-2 py-1 text-left max-sm:gap-2 max-sm:px-0">
					{nameContent}
				</span>
			</StretchedOpenButton>
		);
	}

	// One accessible open action shared by the whole row: the shared
	// stretched-open button in the row header stretches its hit area over
	// the relatively positioned row. Cell content sits below that area, so
	// only genuinely interactive descendants are lifted above it: native
	// interactive elements and any element carrying tabindex (custom role
	// widgets carry tabindex), excluding the row-open button itself. Plain
	// text and spans — notably the amount and leading wrappers — stay
	// static so their clicks fall through to the stretched ::after and
	// open the row. Read-only rows render no action and no stretched area.
	const RAISE_INTERACTIVE =
		"[&_a]:relative [&_a]:z-10 [&_button:not([data-row-open])]:relative [&_button:not([data-row-open])]:z-10 [&_input]:relative [&_input]:z-10 [&_select]:relative [&_select]:z-10 [&_textarea]:relative [&_textarea]:z-10 [&_label]:relative [&_label]:z-10 [&_summary]:relative [&_summary]:z-10 [&_[tabindex]:not([data-row-open])]:relative [&_[tabindex]:not([data-row-open])]:z-10";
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
			<TableHead
				scope="row"
				className={transactionCellStyles({ column: "name" })}
			>
				{leading != null ? (
					<div className="flex w-full min-w-0 items-center gap-2 max-sm:gap-1.5">
						<span className="flex shrink-0 items-center">{leading}</span>
						{nameCell(nameContent, props, title, true)}
					</div>
				) : (
					nameCell(nameContent, props, title, false)
				)}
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
