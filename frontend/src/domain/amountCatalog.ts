import type {
	AmountTemplate,
	JsonValue,
	TransactionAmountResolution,
} from "../api/contracts.ts";

// Frontend-owned copy: all human words live here, not in the backend.
// The backend exposes only wiring (names, field keys, kinds); unknown
// backend names get a generic entry built from the backend description.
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

function numberField(
	key: string,
	label: string,
	path: string[],
	value: number,
	placeholder: string,
	step = "0.01",
): AmountFieldDescriptor {
	return {
		key,
		label,
		path,
		default: String(value),
		control: "number",
		placeholder,
		step,
		numeric: true,
	};
}

function accountField(
	key: string,
	label: string,
	path: string[],
	value: string,
	options: AmountFieldDescriptor["options"] = "accounts",
): AmountFieldDescriptor {
	return {
		key,
		label,
		path,
		default: value,
		control: "select",
		options,
		emptyLabel: "Pick an account",
		accountDefault: true,
	};
}

const bracketDefault = JSON.stringify(
	[
		{ upTo: 2066.67, rate: 0.1 },
		{ upTo: null, rate: 0.12 },
	],
	null,
	1,
);

/**
 * Single source for built-in recipe copy, editable fields and expression
 * shapes. `FALLBACK_TEMPLATES`, the builder's field paths and the builder's
 * default JSON all come from these recipes.
 */
export const AMOUNT_RECIPES: AmountRecipe[] = [
	{
		id: "fixed",
		label: "Fixed amount",
		summary: "Same dollars every time. Example: $500 monthly investing.",
		whenToUse: "Rent, fixed savings, any bill that never changes.",
		resolver: "expression",
		fields: [
			numberField(
				"amount",
				"Dollars each time",
				["config", "expression"],
				500,
				"e.g. 500",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "500" },
			inputs: {},
		},
	},
	{
		id: "growth",
		label: "Grows yearly by %",
		summary:
			"Starts at a base amount, then grows by a yearly percent from the start date.",
		whenToUse: "Salary that rises 3% a year, rent that climbs.",
		resolver: "expression",
		fields: [
			numberField(
				"base",
				"Starting dollars",
				["inputs", "base", "value"],
				500,
				"e.g. 500",
			),
			numberField(
				"annualGrowthRate",
				"Yearly growth (0.03 = 3%)",
				["inputs", "growth", "arguments", "annualGrowthRate"],
				0.03,
				"e.g. 0.03",
				"0.001",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "(base) * growth" },
			inputs: {
				base: { source: "literal", value: 500 },
				growth: {
					source: "provider",
					provider: "growth-factor",
					arguments: { annualGrowthRate: 0.03 },
				},
			},
		},
	},
	{
		id: "account-percent",
		label: "Percent of account",
		summary: "A percent of a live account balance. Example: 4% withdrawal.",
		whenToUse: "Withdrawals tied to balance, fees tied to what you owe.",
		resolver: "expression",
		fields: [
			accountField(
				"accountId",
				"Account",
				["inputs", "balance", "arguments", "id"],
				"brokerage",
			),
			numberField(
				"pct",
				"Percent (0.04 = 4%)",
				["inputs", "pct", "value"],
				0.04,
				"e.g. 0.04",
				"0.001",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "balance * pct" },
			inputs: {
				balance: {
					source: "provider",
					provider: "account-balance",
					arguments: { id: "brokerage" },
				},
				pct: { source: "literal", value: 0.04 },
			},
		},
	},
	{
		id: "schedule-percent",
		label: "Percent of another schedule",
		summary:
			"Use a schedule's latest realized amount for employer match or automatic investing. Before its first occurrence, this amount is zero.",
		whenToUse: "Contributions that scale with another scheduled payment.",
		resolver: "expression",
		fields: [
			{
				key: "reference",
				label: "Based on schedule",
				path: ["inputs", "base", "arguments", "id"],
				default: "salary",
				control: "select",
				options: "schedules",
				emptyLabel: "Pick a schedule",
			},
			numberField(
				"percent",
				"Share (0.1 = 10%)",
				["inputs", "share", "value"],
				0.1,
				"e.g. 0.1",
				"0.001",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "base * share" },
			inputs: {
				base: {
					source: "provider",
					provider: "model-value",
					arguments: { id: "salary" },
				},
				share: { source: "literal", value: 0.1 },
			},
		},
	},
	{
		id: "investment-growth",
		label: "Investment growth",
		summary:
			"Balance times a yearly rate, split across paychecks. Add wobble to model uncertainty ranges.",
		whenToUse: "Brokerage or savings growth with optional volatility.",
		resolver: "expression",
		fields: [
			{
				...accountField(
					"refId",
					"Balance to grow",
					["inputs", "brokerage", "arguments", "id"],
					"brokerage",
				),
				emptyLabel: "Pick an account",
			},
			numberField(
				"annualRate",
				"Yearly rate (0.07 = 7%)",
				["inputs", "rate", "arguments", "annualRate"],
				0.07,
				"e.g. 0.07",
				"0.001",
			),
			numberField(
				"volatility",
				"Wobble (0 = exact, 0.12 = bumpy)",
				["inputs", "rate", "arguments", "volatility"],
				0.12,
				"e.g. 0.12",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "brokerage * rate" },
			inputs: {
				brokerage: {
					source: "provider",
					provider: "account-balance",
					arguments: { id: "brokerage" },
				},
				rate: {
					source: "provider",
					provider: "occurrence-rate",
					arguments: { annualRate: 0.07, volatility: 0.12 },
				},
			},
		},
		normalizeProvider: {
			path: ["inputs", "brokerage"],
			provider: "account-balance",
		},
	},
	{
		id: "owed-balance",
		label: "Pay the balance owed",
		summary:
			"Pay the negative balance at each occurrence, or zero when nothing is owed. This is not a statement balance or a lender minimum.",
		whenToUse: "Paying a card or loan down to zero.",
		resolver: "expression",
		fields: [
			{
				...accountField(
					"accountId",
					"Debt account",
					["inputs", "balance", "arguments", "id"],
					"prime_card",
				),
				options: "debtAccounts",
				emptyLabel: "Pick a debt account",
			},
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "(abs(balance) - balance) / 2" },
			inputs: {
				balance: {
					source: "provider",
					provider: "account-balance",
					arguments: { id: "prime_card" },
				},
			},
		},
	},
	{
		id: "debt-minimum",
		label: "Card minimum due",
		summary: "Pays exactly what the card requires, no more.",
		whenToUse: "Minimum-only debt payments.",
		resolver: "expression",
		fields: [
			accountField(
				"accountId",
				"Card account",
				["inputs", "minimum", "arguments", "id"],
				"prime_card",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "minimum" },
			inputs: {
				minimum: {
					source: "provider",
					provider: "terms-minimum",
					arguments: { id: "prime_card" },
				},
			},
		},
	},
	{
		id: "late-fee",
		label: "Late fee if short",
		summary: "Adds a flat fee only when the payment was short this month.",
		whenToUse: "Model penalties without overcharging on-time months.",
		resolver: "expression",
		fields: [
			{
				key: "paymentId",
				label: "Payment to check",
				path: ["inputs", "fee", "arguments", "payment"],
				default: "card_payment",
				control: "select",
				options: "transactions",
				emptyLabel: "Pick a transaction",
			},
			accountField(
				"accountId",
				"Card account",
				["inputs", "fee", "arguments", "account"],
				"prime_card",
			),
			numberField(
				"fee",
				"Fee dollars",
				["inputs", "fee", "arguments", "fee"],
				30,
				"e.g. 30",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "fee" },
			inputs: {
				fee: {
					source: "provider",
					provider: "late-fee",
					arguments: {
						payment: "card_payment",
						account: "prime_card",
						fee: 30,
					},
				},
			},
		},
	},
	{
		id: "low-balance-fee",
		label: "Low-balance fee",
		summary: "Adds a flat fee only when the balance drops below a limit.",
		whenToUse: "Bank fees tied to minimum balances.",
		resolver: "expression",
		fields: [
			accountField(
				"accountId",
				"Account",
				["inputs", "fee", "arguments", "account"],
				"checking",
			),
			numberField(
				"threshold",
				"Balance limit",
				["inputs", "fee", "arguments", "threshold"],
				1500,
				"e.g. 1500",
			),
			numberField(
				"fee",
				"Fee dollars",
				["inputs", "fee", "arguments", "fee"],
				12,
				"e.g. 12",
			),
		],
		skeleton: {
			resolver: "expression",
			config: { expression: "fee" },
			inputs: {
				fee: {
					source: "provider",
					provider: "balance-fee",
					arguments: { account: "checking", threshold: 1500, fee: 12 },
				},
			},
		},
	},
	{
		id: "federal-tax",
		label: "Federal tax owed",
		summary:
			"Progressive tax on one paycheck: gross pay minus the 401(k) slice, minus the deduction, through the bracket table.",
		whenToUse: "Tax withholding rules that read gross and 401(k) rules.",
		resolver: "progressive-bracket",
		fields: [
			{
				key: "grossId",
				label: "Gross pay transaction",
				path: ["inputs", "gross", "arguments", "id"],
				default: "salary",
				control: "select",
				options: "transactions",
				emptyLabel: "Pick gross pay",
			},
			{
				key: "pretaxId",
				label: "Pre-tax slice transaction",
				path: ["inputs", "pretax", "arguments", "id"],
				default: "salary_401k",
				control: "select",
				options: "transactions",
				emptyLabel: "Pick pre-tax slice",
			},
			numberField(
				"deduction",
				"Deduction per paycheck",
				["config", "deduction"],
				1341.67,
				"e.g. 1341.67",
			),
			{
				key: "brackets",
				label: "Brackets (JSON: upTo per paycheck, rate 0–1)",
				path: ["config", "brackets"],
				default: bracketDefault,
				control: "textarea",
				json: true,
				className: "type-code",
			},
		],
		skeleton: {
			resolver: "progressive-bracket",
			config: {
				deduction: 1341.67,
				brackets: [
					{ upTo: 2066.67, rate: 0.1 },
					{ upTo: null, rate: 0.12 },
				],
			},
			inputs: {
				gross: {
					source: "provider",
					provider: "model-value",
					arguments: { id: "salary" },
				},
				pretax: {
					source: "provider",
					provider: "model-value",
					arguments: { id: "salary_401k" },
				},
			},
		},
	},
];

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
