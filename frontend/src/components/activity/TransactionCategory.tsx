import { useId, useState } from "react";
import { LoaderCircle } from "lucide-react";
import { categorizeTransaction } from "@/api/generated/endpoints.ts";
import {
	categoryGroup,
	isAssignableCategory,
	transactionCategoryLabel,
	transactionCategoryLabels,
	transactionCategorySourceLabel,
	transactionCategorySourceOf,
	type AssignableCategory,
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
import { CategoryPicker } from "../categories/CategoryPicker.tsx";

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
				<CategoryPicker
					id={triggerId}
					value={selected}
					disabled={disabled}
					ariaLabelledby={[labelId, valueId, sourceLabel ? sourceId : ""]
						.filter(Boolean)
						.join(" ")}
					ariaBusy={saving || loading}
					className={`${transactionDetailControlStyles} w-full min-w-0`}
					selectedLabel={selectedLabel}
					valueId={valueId}
					valueMuted={showInferredGroupHint}
					trailing={
						<>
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
						</>
					}
					onValueChange={(next) => {
						if (next === null || !isAssignableCategory(next)) return;
						setDraft(next);
						void save(next);
					}}
				/>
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
