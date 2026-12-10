import { useId, useState } from "react";
import {
	ArrowDownLeft,
	ArrowUpRight,
	BriefcaseBusiness,
	Car,
	Clapperboard,
	CreditCard,
	HeartPulse,
	House,
	Landmark,
	LoaderCircle,
	Plane,
	ReceiptText,
	Settings,
	ShoppingBag,
	Sparkles,
	Tag,
	Utensils,
	Wrench,
	type LucideIcon,
} from "lucide-react";
import { categorizeTransaction } from "@/api/generated/endpoints.ts";
import {
	transactionCategoryLabel,
	transactionCategoryOptions,
	transactionCategorySourceLabel,
	transactionCategorySourceOf,
	type TransactionCategory as TransactionCategoryKey,
} from "../../domain/categories.ts";
import { refreshTransactions } from "../../state/workspaceResources.ts";
import { useSavedTransactions } from "../../state/savedState.ts";
import { performSave } from "../../state/workspaceWrites.ts";
import { Button } from "@/components/ui/button.tsx";
import { Field, FieldLabel } from "@/components/ui/field.tsx";
import {
	transactionDetailControlStyles,
	transactionDetailFieldStyles,
	transactionDetailLabelStyles,
} from "./activityStyles.ts";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";

const categoryIcons: Record<TransactionCategoryKey, LucideIcon> = {
	INCOME: BriefcaseBusiness,
	TRANSFER_IN: ArrowDownLeft,
	TRANSFER_OUT: ArrowUpRight,
	LOAN_PAYMENTS: CreditCard,
	BANK_FEES: ReceiptText,
	ENTERTAINMENT: Clapperboard,
	FOOD_AND_DRINK: Utensils,
	GENERAL_MERCHANDISE: ShoppingBag,
	HOME_IMPROVEMENT: Wrench,
	MEDICAL: HeartPulse,
	PERSONAL_CARE: Sparkles,
	GENERAL_SERVICES: Settings,
	GOVERNMENT_AND_NON_PROFIT: Landmark,
	TRANSPORTATION: Car,
	TRAVEL: Plane,
	RENT_AND_UTILITIES: House,
};

/**
 * Category assignment is sidecar metadata, so it saves on its own instead of
 * riding the transaction form. It renders as one label/value row beside the
 * other transaction metadata, with a picker that shows one icon per category.
 * Pending bank rows stay editable because the transaction ID survives
 * settlement.
 */
export function TransactionCategory({
	transactionId,
	readOnly,
}: {
	transactionId: string;
	readOnly?: boolean;
}) {
	const [draft, setDraft] = useState<string | null>(null);
	const [saving, setSaving] = useState(false);
	const savedTransactions = useSavedTransactions();
	const loading = savedTransactions === null;
	const saved = savedTransactions?.find((row) => row.id === transactionId);
	const unavailable = !loading && !saved;
	const normalizedSource = transactionCategorySourceOf(saved?.categorySource);
	const selected = draft ?? saved?.category ?? "";
	const selectedLabel = loading
		? "Loading category…"
		: unavailable
			? "Category unavailable"
			: (transactionCategoryLabel(selected) ?? "Not categorized");
	const sourceLabel = normalizedSource
		? transactionCategorySourceLabel(normalizedSource)
		: null;
	const canReset = !loading && !unavailable && normalizedSource === "user";
	const disabled = readOnly || saving || loading || unavailable;
	const id = useId();
	const labelId = `${id}-label`;
	const triggerId = `${id}-trigger`;
	const valueId = `${id}-value`;
	const sourceId = `${id}-source`;

	const save = async (next: string | null) => {
		if (saving || loading || !saved) return;
		setSaving(true);
		await performSave({
			call: () =>
				categorizeTransaction(transactionId, {
					category: next as TransactionCategoryKey | null,
				}),
			refresh: refreshTransactions,
			failureMessage: "The category could not be saved.",
		});
		setSaving(false);
		setDraft(null);
	};

	return (
		<Field
			data-detail-row
			orientation="horizontal"
			className={transactionDetailFieldStyles}
		>
			<FieldLabel
				id={labelId}
				htmlFor={triggerId}
				className={transactionDetailLabelStyles}
			>
				Category
			</FieldLabel>
			<div className="flex min-w-0 flex-col items-start gap-2">
				<Select
					value={selected}
					disabled={disabled}
					onValueChange={(next) => {
						setDraft(next);
						void save(next);
					}}
				>
					<SelectTrigger
						id={triggerId}
						aria-labelledby={[labelId, valueId, sourceLabel ? sourceId : ""]
							.filter(Boolean)
							.join(" ")}
						aria-busy={saving || loading}
						className={`${transactionDetailControlStyles} w-full min-w-0`}
					>
						<span id={valueId} className="min-w-0 flex-1">
							<SelectValue>{selectedLabel}</SelectValue>
						</span>
						{sourceLabel && (
							<span id={sourceId} className="sr-only">
								{sourceLabel}
							</span>
						)}
						{saving && (
							<LoaderCircle
								size={16}
								aria-hidden="true"
								className="flex-none motion-safe:animate-spin text-muted-foreground"
							/>
						)}
					</SelectTrigger>
					<SelectContent>
						{transactionCategoryOptions.map((option) => {
							const Icon =
								categoryIcons[option.value as TransactionCategoryKey] ?? Tag;
							return (
								<SelectItem key={option.value} value={option.value}>
									<Icon
										size={16}
										aria-hidden="true"
										className="flex-none text-muted-foreground"
									/>
									<span className="min-w-0 flex-1 truncate">
										{option.label}
									</span>
								</SelectItem>
							);
						})}
					</SelectContent>
				</Select>
				{canReset && (
					<Button
						type="button"
						variant="link"
						size="sm"
						disabled={disabled}
						onClick={() => void save(null)}
						className="shrink-0"
					>
						Use automatic
					</Button>
				)}
			</div>
		</Field>
	);
}
