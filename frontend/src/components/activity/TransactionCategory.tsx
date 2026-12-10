import { useId, useState } from "react";
import {
	ArrowDownLeft,
	ArrowUpRight,
	BriefcaseBusiness,
	Bus,
	Car,
	CarTaxiFront,
	Clapperboard,
	Coffee,
	CreditCard,
	Fuel,
	HeartPulse,
	House,
	Landmark,
	LoaderCircle,
	Plane,
	ReceiptText,
	Settings,
	ShoppingBag,
	ShoppingBasket,
	Sparkles,
	Tag,
	Utensils,
	UtensilsCrossed,
	Wrench,
	type LucideIcon,
} from "lucide-react";
import { categorizeTransaction } from "@/api/generated/endpoints.ts";
import {
	categoryGroup,
	isAssignableCategory,
	transactionCategoryLabel,
	transactionCategoryLabels,
	transactionCategoryPickerOptions,
	transactionCategorySourceLabel,
	transactionCategorySourceOf,
	type AssignableCategory,
	type TransactionCategoryGroup,
	type TransactionCategoryLeafOption,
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
	SelectGroup,
	SelectGroupLabel,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";

export const categoryIcons: Record<TransactionCategoryGroup, LucideIcon> = {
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

export const leafCategoryIcons: Partial<
	Record<AssignableCategory, LucideIcon>
> = {
	FOOD_AND_DRINK_GROCERIES: ShoppingBasket,
	FOOD_AND_DRINK_DINING_OUT: UtensilsCrossed,
	FOOD_AND_DRINK_COFFEE: Coffee,
	TRANSPORTATION_PUBLIC_TRANSIT: Bus,
	TRANSPORTATION_GAS: Fuel,
	TRANSPORTATION_TAXIS_AND_RIDE_SHARES: CarTaxiFront,
};

export function categoryIcon(key: string): LucideIcon {
	if (isAssignableCategory(key)) {
		const leafIcon = leafCategoryIcons[key];
		if (leafIcon) return leafIcon;
	}
	return categoryIcons[categoryGroup(key) as TransactionCategoryGroup] ?? Tag;
}

function renderLeaf(option: TransactionCategoryLeafOption) {
	const Icon = categoryIcon(option.value);
	return (
		<SelectItem key={option.value} value={option.value}>
			<Icon
				size={16}
				aria-hidden="true"
				className="flex-none text-muted-foreground"
			/>
			<span className="min-w-0 flex-1 truncate">{option.label}</span>
		</SelectItem>
	);
}

function isInferredGroupHint(key: string): boolean {
	return (
		Object.hasOwn(transactionCategoryLabels, key) &&
		!isAssignableCategory(key) &&
		categoryGroup(key) === key
	);
}

/**
 * Category assignment is sidecar metadata, so it saves on its own instead of
 * riding the transaction form. It renders as one label/value row beside the
 * other transaction metadata, with a grouped picker that shows a Lucide icon
 * per category. Pending bank rows stay editable because the transaction ID
 * survives settlement.
 */
export function TransactionCategory({
	transactionId,
	readOnly,
}: {
	transactionId: string;
	readOnly?: boolean;
}) {
	const [draft, setDraft] = useState<AssignableCategory | null>(null);
	const [saving, setSaving] = useState(false);
	const savedTransactions = useSavedTransactions();
	const loading = savedTransactions === null;
	const saved = savedTransactions?.find((row) => row.id === transactionId);
	const unavailable = !loading && !saved;
	const normalizedSource = transactionCategorySourceOf(saved?.categorySource);
	const savedCategory = saved?.category ?? null;
	const selected = draft ?? savedCategory ?? "";
	const inferredGroupHint =
		normalizedSource === "inferred" &&
		savedCategory != null &&
		isInferredGroupHint(savedCategory);
	const showInferredGroupHint = draft === null && inferredGroupHint;
	const hintedGroup =
		savedCategory == null ? null : categoryGroup(savedCategory);
	const selectedLabel = loading
		? "Loading category…"
		: unavailable
			? "Category unavailable"
			: showInferredGroupHint
				? `${transactionCategoryLabel(hintedGroup) ?? hintedGroup} · needs a category`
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

	const save = async (next: AssignableCategory | null) => {
		if (saving || loading || !saved) return;
		setSaving(true);
		await performSave({
			call: () =>
				categorizeTransaction(transactionId, {
					category: next,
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
						if (next === null || !isAssignableCategory(next)) return;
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
						<span
							id={valueId}
							className={`min-w-0 flex-1 ${
								showInferredGroupHint ? "text-muted-foreground" : ""
							}`}
						>
							<SelectValue>{selectedLabel}</SelectValue>
						</span>
						{sourceLabel && (
							<span
								id={sourceId}
								className={
									showInferredGroupHint
										? "shrink-0 text-xs text-muted-foreground"
										: "sr-only"
								}
							>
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
						{transactionCategoryPickerOptions.map((option) =>
							option.kind === "group" ? (
								<SelectGroup key={option.key}>
									<SelectGroupLabel>{option.label}</SelectGroupLabel>
									{option.options.map(renderLeaf)}
								</SelectGroup>
							) : (
								renderLeaf(option)
							),
						)}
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
