import { amountRecipe } from "./amountCatalog.ts";
import type { AmountFieldDescriptor } from "./amountCatalog.ts";

function referenceMessage(field: AmountFieldDescriptor): string {
	switch (field.options) {
		case "schedules":
			return "Choose a schedule.";
		case "debtAccounts":
			return "Choose a debt account.";
		case "transactions":
			return "Choose a transaction.";
		default:
			return "Choose an account.";
	}
}

function blankMessage(field: AmountFieldDescriptor): string {
	return field.control === "select"
		? referenceMessage(field)
		: `Enter ${field.label.toLowerCase()}.`;
}

/** Blank required fields cannot travel: the builder falls back to recipe
 * defaults, so an explicit blank would silently save a fabricated value.
 * Which fields are required derives from the selected recipe's own field
 * descriptors, so renaming a catalog field key cannot disable the check.
 * Blank input stays client-blocking; every non-blank value — ranges,
 * references, kinds — goes to the server, which reports its own issue
 * codes with the fields kept. */
export function blankScheduleAmountField({
	templateId,
	fields,
}: {
	templateId: string;
	fields: Record<string, string>;
}): string | null {
	const recipe = amountRecipe(templateId);
	if (!recipe) return null;
	for (const field of recipe.fields) {
		if ((fields[field.key] ?? "").trim() === "") return blankMessage(field);
	}
	return null;
}

/** The schedule form's only client-side amount check is the blank-field
 * block above. Saved custom descriptors keep their server-defined shape
 * and are not constrained here. */
export function validateScheduleAmountDraft({
	templateId,
	fields,
}: {
	templateId: string;
	fields: Record<string, string>;
}): string | null {
	return blankScheduleAmountField({ templateId, fields });
}
