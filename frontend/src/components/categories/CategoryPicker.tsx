import type { ReactNode } from "react";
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
import {
	categoryGroup,
	isAssignableCategory,
	transactionCategoryLabel,
	transactionCategoryPickerOptions,
	type AssignableCategory,
	type TransactionCategoryGroup,
	type TransactionCategoryLeafOption,
} from "../../domain/categories.ts";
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

const leafCategoryIcons: Partial<Record<AssignableCategory, LucideIcon>> = {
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

/**
 * The grouped, spending-first category picker shared by the transaction
 * detail and receipt item drafts. It offers assignable keys only; callers
 * decide what a selection does (the transaction detail saves immediately,
 * a receipt item only updates its draft). With `allowNoCategory`, an empty
 * "No category" item clears the value instead of assigning a key.
 */
export function CategoryPicker({
	id,
	name,
	value,
	onValueChange,
	disabled,
	ariaLabelledby,
	ariaBusy,
	className,
	allowNoCategory = false,
	noCategoryLabel = "No category",
	selectedLabel,
	valueId,
	valueMuted = false,
	trailing,
}: {
	id?: string;
	name?: string;
	value: string;
	onValueChange: (next: string | null) => void;
	disabled?: boolean;
	ariaLabelledby?: string;
	ariaBusy?: boolean;
	className?: string;
	allowNoCategory?: boolean;
	noCategoryLabel?: string;
	selectedLabel?: string;
	valueId?: string;
	valueMuted?: boolean;
	trailing?: ReactNode;
}) {
	const displayLabel =
		selectedLabel ??
		transactionCategoryLabel(value) ??
		(allowNoCategory ? noCategoryLabel : "Not categorized");
	return (
		<Select
			name={name}
			value={value}
			disabled={disabled}
			onValueChange={(next) => onValueChange(next)}
		>
			<SelectTrigger
				id={id}
				aria-labelledby={ariaLabelledby}
				aria-busy={ariaBusy}
				className={className}
			>
				<span
					id={valueId}
					className={`min-w-0 flex-1 ${
						valueMuted ? "text-muted-foreground" : ""
					}`}
				>
					<SelectValue>{displayLabel}</SelectValue>
				</span>
				{trailing}
			</SelectTrigger>
			<SelectContent>
				{allowNoCategory && (
					<SelectItem value="">
						<Tag
							size={16}
							aria-hidden="true"
							className="flex-none text-muted-foreground"
						/>
						<span className="min-w-0 flex-1 truncate">{noCategoryLabel}</span>
					</SelectItem>
				)}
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
	);
}
