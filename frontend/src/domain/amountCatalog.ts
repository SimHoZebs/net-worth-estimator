import type {
	AmountTemplate,
	JsonValue,
	TransactionAmountResolution,
} from "../api/contracts.ts";
import catalog from "./amountRecipes.v1.json";

// The built-in recipe copy, descriptors and editing metadata live in the one
// versioned catalog shared with the backend seeder. Resolver/provider fallback
// copy below covers names the catalog does not declare.
export interface CopyEntry {
	name: string;
	label?: string | null;
	summary?: string | null;
	description?: string | null;
}

export const FALLBACK_RESOLVERS: CopyEntry[] = [
	{
		name: "expression",
		label: "Custom amount",
		summary:
			"You write a simple formula like 500 or (1000) * growth. Each name in the formula needs a value below.",
	},
	{
		name: "progressive-bracket",
		label: "Tax owed",
		summary:
			"Progressive tax on one paycheck: gross pay minus the pre-tax slice, minus the deduction, through the bracket table.",
	},
];

export const FALLBACK_PROVIDERS: CopyEntry[] = [
	{
		name: "model-value",
		label: "Other transaction amount",
		summary:
			"Use the last calculated amount of another paycheck or transaction. Falls back to account balance when no history exists.",
	},
	{
		name: "account-balance",
		label: "Account balance",
		summary:
			"The live balance of one account on that date. Moves with the projection.",
	},
	{
		name: "occurrence-rate",
		label: "Yearly rate per paycheck",
		summary:
			"Turns a yearly percent into one paycheck slice. Example: 7% yearly on a monthly schedule pays about 0.58% each month. Add wobble to model uncertainty.",
	},
	{
		name: "growth-factor",
		label: "Yearly growth",
		summary:
			"Grows over time from the schedule start date. A 3% growth on a monthly schedule compounds each month automatically.",
	},
	{
		name: "terms-minimum",
		label: "Card minimum due",
		summary:
			"What the card company says you must pay: the fixed minimum or a percent of what you owe, whichever is larger.",
	},
	{
		name: "late-fee",
		label: "Late fee (only if short)",
		summary:
			"Charges a flat fee only when last month's payment was short of the minimum due. Otherwise zero.",
	},
	{
		name: "balance-fee",
		label: "Low-balance fee",
		summary:
			"Charges a flat fee only when the account balance sits below a limit on that date. Otherwise zero.",
	},
	{
		name: "claimed-average",
		label: "Average of recent payments",
		summary:
			"Schedule amount follows the robust average of its recent claimed actuals. Occasional one-off spikes are excluded; a genuine price change moves the average. Falls back to the starting amount until enough claims exist.",
	},
];

/** One edited control in an amount recipe: its wire path and its editor. */
export interface AmountFieldDescriptor {
	key: string;
	label: string;
	/** Path inside the TransactionAmountResolution the field writes. */
	path: string[];
	/** Value used by the built-in recipe's fallback JSON. */
	default: string;
	control: "number" | "select" | "textarea";
	/** Select choices; number controls use placeholder and step. */
	options?: "accounts" | "debtAccounts" | "transactions" | "schedules";
	emptyLabel?: string;
	placeholder?: string;
	step?: string;
	/** Select a workspace account instead of the stored default. */
	accountDefault?: boolean;
	/** Stored as a number, not a string. */
	numeric?: boolean;
	/** Stored as parsed JSON, with the default as its JSON text. */
	json?: boolean;
	/** JSON text shown in a textarea. */
	textarea?: boolean;
	className?: string;
}

/** One built-in amount recipe: copy, fields and an expression skeleton. */
export interface AmountRecipe {
	id: string;
	label: string;
	summary: string;
	whenToUse: string;
	resolver: "expression" | "progressive-bracket";
	fields: AmountFieldDescriptor[];
	/** Expression shape and fixed inputs; field paths are applied onto it. */
	skeleton: TransactionAmountResolution;
	/** Reassert a provider after a saved amount is patched. */
	normalizeProvider?: { path: string[]; provider: string };
}

/**
 * The eleven built-in recipes come from one versioned catalog shared with the
 * backend seeder. Editing copy, descriptors, or fields happens in
 * amountRecipes.v1.json; scripts/refresh-amount-recipes syncs the Go copy.
 */
export const AMOUNT_RECIPES_VERSION = catalog.version;
export const AMOUNT_RECIPES = catalog.recipes as unknown as AmountRecipe[];

export function amountRecipe(id: string): AmountRecipe | undefined {
	return AMOUNT_RECIPES.find((recipe) => recipe.id === id);
}

/** Default JSON shown by the brackets textarea, owned by its recipe. */
export const DEFAULT_BRACKETS_JSON = (() => {
	const field = amountRecipe("federal-tax")?.fields.find(
		(candidate) => candidate.key === "brackets",
	);
	return field?.default ?? "[]";
})();

export function readPath(value: unknown, path: string[]): unknown {
	return path.reduce<unknown>(
		(current, key) =>
			current && typeof current === "object"
				? (current as Record<string, unknown>)[key]
				: undefined,
		value,
	);
}

export function writePath(value: unknown, path: string[], next: unknown): void {
	if (!path.length) return;
	let target = value as Record<string, unknown>;
	for (const key of path.slice(0, -1)) {
		if (!target[key] || typeof target[key] !== "object") target[key] = {};
		target = target[key] as Record<string, unknown>;
	}
	target[path[path.length - 1]!] = next;
}

/**
 * Build the wire amount from one recipe's skeleton and the edited fields.
 * Account selectors fall back to the first eligible workspace account; every
 * other field falls back to its declared default.
 */
export function buildAmount(
	recipe: AmountRecipe,
	fields: Record<string, string>,
	firstAccount: string,
): TransactionAmountResolution {
	const amount = structuredClone(recipe.skeleton);
	for (const field of recipe.fields) {
		const raw = fields[field.key] || field.default;
		let value: unknown = raw;
		if (field.accountDefault) value = fields[field.key] || firstAccount;
		if (field.json) {
			try {
				const parsed: unknown = JSON.parse(raw || "[]");
				value = Array.isArray(parsed) ? (parsed as JsonValue[]) : [];
			} catch {
				value = [];
			}
		} else if (field.numeric || field.key === "amount") {
			const parsed = Number(raw);
			value = Number.isFinite(parsed) ? parsed : Number(field.default);
			if (field.key === "amount") value = String(value);
		}
		writePath(amount, field.path, value);
	}
	return amount;
}

export const FALLBACK_TEMPLATES: AmountTemplate[] = AMOUNT_RECIPES.map(
	(recipe) => ({
		id: recipe.id,
		label: recipe.label,
		summary: recipe.summary,
		whenToUse: recipe.whenToUse,
		resolver: recipe.resolver,
		// The skeleton already carries the built-in wire defaults. Applying
		// edited fields with a placeholder account would replace recipe IDs
		// such as brokerage and prime_card with a workspace account.
		amount: structuredClone(recipe.skeleton),
	}),
);

export function plainLanguageForAmount(
	amount: TransactionAmountResolution | null | undefined,
): string {
	if (!amount) return "No amount set.";
	if (amount.resolver === "progressive-bracket") {
		return "Tax owed: progressive brackets on gross pay minus the pre-tax slice and deduction.";
	}
	const expression =
		(amount.config as Record<string, unknown> | null)?.expression ?? "";
	if (typeof expression !== "string" || !expression.trim()) {
		return "Calculated from the values you pick below.";
	}
	const trimmed = expression.trim();
	if (/^-?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?$/i.test(trimmed)) {
		return `Fixed amount of $${trimmed} every time.`;
	}
	return "Calculated from the values you pick below.";
}

// Built-in recipe names the builder knows how to render field editors for.
// Server presets with other names render their stored amount directly.
export const BUILT_IN_TEMPLATE_IDS: ReadonlySet<string> = new Set(
	FALLBACK_TEMPLATES.map((template) => template.id),
);

export function presetToTemplate(preset: {
	name: string;
	label: string;
	summary?: string | null;
	whenUse?: string | null;
	amount: TransactionAmountResolution;
}): AmountTemplate {
	return {
		id: preset.name,
		label: preset.label,
		summary: preset.summary ?? undefined,
		whenToUse: preset.whenUse ?? undefined,
		amount: preset.amount,
	};
}
