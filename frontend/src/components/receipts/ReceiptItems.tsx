import { Plus, X } from "lucide-react";
import { emptyReceiptItem, type ReceiptItemDraft } from "@/domain/receipt.ts";
import { isAssignableCategory } from "@/domain/categories.ts";
import { CategoryPicker } from "@/components/categories/CategoryPicker.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Field,
	FieldLabel,
	FieldLegend,
	FieldSet,
} from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import { cn } from "@/lib/utils.ts";
import type { ReactNode } from "react";

function ItemField({
	id,
	label,
	wide,
	children,
}: {
	id: string;
	label: string;
	wide?: boolean;
	children: (id: string) => ReactNode;
}) {
	return (
		<Field className={cn("min-w-0", wide && "sm:col-span-2")}>
			<FieldLabel id={`${id}-label`} htmlFor={id}>
				{label}
			</FieldLabel>
			{children(id)}
		</Field>
	);
}

export function ReceiptItems({
	items,
	disabled,
	onChange,
}: {
	items: ReceiptItemDraft[];
	disabled: boolean;
	onChange: (items: ReceiptItemDraft[]) => void;
}) {
	const update = (index: number, patch: Partial<ReceiptItemDraft>) =>
		onChange(
			items.map((item, i) => (i === index ? { ...item, ...patch } : item)),
		);
	return (
		<section className="flex flex-col gap-3" aria-label="Receipt items">
			<div className="flex items-center justify-between gap-3">
				<h3 className="text-sm font-semibold">Line items</h3>
				{!disabled && (
					<Button
						variant="secondary"
						size="sm"
						disabled={items.length >= 200}
						onClick={() => onChange([...items, emptyReceiptItem()])}
					>
						<Plus size={14} aria-hidden="true" />
						Add item
					</Button>
				)}
			</div>
			{items.length === 0 && (
				<p className="text-sm text-muted-foreground">
					No item details recorded.
				</p>
			)}
			{items.map((item, index) => (
				<FieldSet
					key={index}
					disabled={disabled}
					className="grid gap-3 sm:grid-cols-2"
				>
					<FieldLegend>Item {index + 1}</FieldLegend>
					<ItemField id={`item-${index}-description`} label="Description" wide>
						{(id) => (
							<Input
								id={id}
								name={`item-${index}-description`}
								value={item.description}
								maxLength={300}
								required
								onChange={(event) =>
									update(index, { description: event.target.value })
								}
							/>
						)}
					</ItemField>
					<ItemField id={`item-${index}-quantity`} label="Quantity">
						{(id) => (
							<Input
								id={id}
								name={`item-${index}-quantity`}
								type="number"
								min="0.001"
								step="any"
								value={item.quantity}
								onChange={(event) =>
									update(index, { quantity: event.target.value })
								}
							/>
						)}
					</ItemField>
					<ItemField id={`item-${index}-unit-price`} label="Unit price (USD)">
						{(id) => (
							<Input
								id={id}
								name={`item-${index}-unit-price`}
								inputMode="decimal"
								value={item.unitPrice}
								onChange={(event) =>
									update(index, { unitPrice: event.target.value })
								}
							/>
						)}
					</ItemField>
					<ItemField id={`item-${index}-total`} label="Item total (USD)">
						{(id) => (
							<Input
								id={id}
								name={`item-${index}-total`}
								inputMode="decimal"
								value={item.total}
								onChange={(event) =>
									update(index, { total: event.target.value })
								}
							/>
						)}
					</ItemField>
					<ItemField id={`item-${index}-category`} label="Category">
						{(id) => (
							<CategoryPicker
								id={id}
								name={`item-${index}-category`}
								value={item.category}
								disabled={disabled}
								allowNoCategory
								ariaLabelledby={`${id}-label ${id}-value`}
								valueId={`${id}-value`}
								className="w-full min-w-0"
								onValueChange={(next) => {
									if (next === "") {
										update(index, { category: "" });
									} else if (next !== null && isAssignableCategory(next)) {
										update(index, { category: next });
									}
								}}
							/>
						)}
					</ItemField>
					{!disabled && (
						<div className="flex justify-end sm:col-span-2">
							<Button
								variant="ghost"
								size="icon"
								aria-label={`Remove item ${index + 1}`}
								onClick={() => onChange(items.filter((_, i) => i !== index))}
							>
								<X size={18} aria-hidden="true" />
							</Button>
						</div>
					)}
				</FieldSet>
			))}
		</section>
	);
}
