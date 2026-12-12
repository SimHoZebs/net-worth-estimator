import { isRecord } from "../domain/guards.ts";
import {
	EVALUATION_KINDS,
	type AccountKind,
	type BackendAccount,
	type BackendCheckpoint,
	type BackendPlannedPurchase,
	type BackendSchedule,
	type BackendTransaction,
	type EvaluationTables,
	type FinancialModel,
	type JsonValue,
	type Recurrence,
	type TransactionAmountResolution,
} from "./contracts.ts";
import {
	AccountDisplayBasis,
	AccountKind as AccountKindValues,
	RecurrenceMonthlyMode,
	RecurrenceUnit,
} from "./generated/model/index.ts";
import type { AccountDisplayBasis as AccountDisplayBasisType } from "./generated/model/index.ts";
import type { AmountInputBinding, EvaluationInstance } from "./contracts.ts";

export class ModelImportError extends Error {
	readonly detail: string;

	constructor({ detail, cause }: { detail: string; cause?: unknown }) {
		super(detail, { cause });
		this.name = "ModelImportError";
		this.detail = detail;
	}
}

export const MAX_IMPORT_BYTES = 2_000_000;

/**
 * The envelope and preview shape the file predicate actually checks: a
 * source path, row identity fields on accounts/transactions/schedules,
 * checkpoint account/balance/time, and array-ness per evaluation table.
 * Rows keep their remaining file fields at runtime, but this type claims
 * only the checked fields. A full `FinancialModel` is never claimed from
 * the predicate; `toFinancialModel` constructs one explicitly at import.
 */
export type FinancialModelPreviewRow = {
	id: string;
	name: string;
	enabled: boolean;
	[key: string]: unknown;
};

export type FinancialModelPreviewCheckpointRow = {
	AccountId: string;
	Balance: number;
	observedAt: number;
};

export type FinancialModelPreview = {
	sourcePath: string;
	accounts: FinancialModelPreviewRow[];
	checkpoints: FinancialModelPreviewCheckpointRow[];
	transactions: FinancialModelPreviewRow[];
	schedules?: FinancialModelPreviewRow[];
	evaluations: {
		[kind in (typeof EVALUATION_KINDS)[number]]?: unknown[] | null;
	};
	[key: string]: unknown;
};

function isEvaluationTables(value: unknown): boolean {
	// A missing or null table decodes as empty everywhere; only a present
	// non-array value is unsafe. Unknown keys are ignored, as before.
	return (
		isRecord(value) &&
		EVALUATION_KINDS.every(
			(kind) =>
				value[kind] === undefined ||
				value[kind] === null ||
				Array.isArray(value[kind]),
		)
	);
}

// Import preview checks only the envelope; the server validates cross-field rules.
export function isFinancialModelPreview(
	value: unknown,
): value is FinancialModelPreview {
	if (
		!isRecord(value) ||
		typeof value.sourcePath !== "string" ||
		!isEvaluationTables(value.evaluations)
	)
		return false;
	if (
		!Array.isArray(value.accounts) ||
		!Array.isArray(value.checkpoints) ||
		!Array.isArray(value.transactions) ||
		(value.schedules !== undefined && !Array.isArray(value.schedules))
	)
		return false;
	const accountsValid = value.accounts.every(
		(item) =>
			isRecord(item) &&
			typeof item.id === "string" &&
			typeof item.name === "string" &&
			typeof item.enabled === "boolean",
	);
	const checkpointsValid = value.checkpoints.every(
		(item) =>
			isRecord(item) &&
			typeof item.AccountId === "string" &&
			typeof item.Balance === "number" &&
			typeof item.observedAt === "number",
	);
	const transactionsValid = value.transactions.every(
		(item) =>
			isRecord(item) &&
			typeof item.id === "string" &&
			typeof item.name === "string" &&
			typeof item.enabled === "boolean",
	);
	const rulesValid =
		value.schedules === undefined ||
		value.schedules.every(
			(item) =>
				isRecord(item) &&
				typeof item.id === "string" &&
				typeof item.name === "string" &&
				typeof item.enabled === "boolean",
		);
	return accountsValid && checkpointsValid && transactionsValid && rulesValid;
}

export function parseFinancialModelPreview({
	text,
	malformedMessage,
}: {
	text: string;
	malformedMessage: string;
}): FinancialModelPreview | ModelImportError {
	try {
		const value: unknown = JSON.parse(text);
		if (!isFinancialModelPreview(value))
			return new ModelImportError({
				detail:
					"Choose a Waypoint server model JSON file with accounts, checkpoints, transactions, and evaluations.",
			});
		// Missing or null evaluation tables decode as empty, matching the
		// server, so the preview counts read plain arrays.
		const evaluations: FinancialModelPreview["evaluations"] = {};
		for (const kind of EVALUATION_KINDS)
			evaluations[kind] = value.evaluations[kind] ?? [];
		return { ...value, evaluations };
	} catch (cause) {
		return new ModelImportError({ detail: malformedMessage, cause });
	}
}

function constructionError(detail: string): never {
	throw new ModelImportError({ detail });
}

function finiteNumber(value: unknown): value is number {
	return typeof value === "number" && Number.isFinite(value);
}

function requiredStringField(
	record: Record<string, unknown>,
	key: string,
	owner: string,
): string {
	const value = record[key];
	if (typeof value !== "string")
		constructionError(`${owner} must declare a ${key}.`);
	return value as string;
}

function nullableStringField(
	record: Record<string, unknown>,
	key: string,
	owner: string,
): string | null {
	const value = record[key];
	if (value === undefined || value === null) return null;
	if (typeof value !== "string")
		constructionError(`${owner} has an invalid ${key}.`);
	return value as string;
}

function nullableNumberField(
	record: Record<string, unknown>,
	key: string,
	owner: string,
): number | null {
	const value = record[key];
	if (value === undefined || value === null) return null;
	if (!finiteNumber(value))
		constructionError(`${owner} has an invalid ${key}.`);
	return value as number;
}

function requiredNumberField(
	record: Record<string, unknown>,
	key: string,
	owner: string,
): number {
	const value = record[key];
	if (!finiteNumber(value))
		constructionError(`${owner} has an invalid ${key}.`);
	return value as number;
}

function numberFieldWithDefault(
	record: Record<string, unknown>,
	key: string,
	owner: string,
	fallback: number,
): number {
	const value = record[key];
	if (value === undefined) return fallback;
	if (!finiteNumber(value))
		constructionError(`${owner} has an invalid ${key}.`);
	return value as number;
}

function stringArrayField(
	record: Record<string, unknown>,
	key: string,
	owner: string,
): string[] | null {
	const value = record[key];
	if (value === undefined || value === null) return null;
	if (!Array.isArray(value) || value.some((item) => typeof item !== "string"))
		constructionError(`${owner} has an invalid ${key}.`);
	return [...(value as string[])];
}

function isJsonValue(value: unknown): value is JsonValue {
	if (
		value === null ||
		typeof value === "string" ||
		typeof value === "boolean" ||
		finiteNumber(value)
	)
		return true;
	if (Array.isArray(value)) return value.every(isJsonValue);
	if (isRecord(value)) return Object.values(value).every(isJsonValue);
	return false;
}

function buildAmountBinding(value: unknown, owner: string): AmountInputBinding {
	if (!isRecord(value))
		constructionError(`${owner} has an invalid amount input binding.`);
	// The server binding union admits only source/value/provider/arguments,
	// and each variant only its own fields: a literal carries only
	// {source,value}, a provider only {source,provider,arguments}. Stray
	// cross-variant or unknown fields are rejected, never dropped.
	if (
		Object.keys(value).some(
			(key) =>
				key !== "source" &&
				key !== "value" &&
				key !== "provider" &&
				key !== "arguments",
		)
	)
		constructionError(`${owner} has an invalid amount input binding.`);
	const carries = (key: string) =>
		Object.prototype.hasOwnProperty.call(value, key);
	if (value.source === "literal") {
		if (
			carries("provider") ||
			carries("arguments") ||
			!finiteNumber(value.value)
		)
			constructionError(`${owner} has an invalid amount input binding.`);
		return { source: "literal", value: value.value as number };
	}
	if (value.source === "provider") {
		if (
			carries("value") ||
			typeof value.provider !== "string" ||
			value.provider === "" ||
			!isRecord(value.arguments)
		)
			constructionError(`${owner} has an invalid amount input binding.`);
		return {
			source: "provider",
			provider: value.provider as string,
			arguments: value.arguments,
		};
	}
	return constructionError(`${owner} has an invalid amount input binding.`);
}

function buildAmount(
	value: unknown,
	owner: string,
): TransactionAmountResolution {
	if (!isRecord(value)) constructionError(`${owner} must declare an amount.`);
	const resolver = requiredStringField(value, "resolver", owner);
	if (!isJsonValue(value.config))
		constructionError(`${owner} has an invalid amount config.`);
	const inputs = value.inputs;
	if (inputs === undefined || inputs === null)
		return { resolver, config: value.config, inputs: {} };
	if (!isRecord(inputs))
		constructionError(`${owner} has invalid amount inputs.`);
	const built: Record<string, AmountInputBinding> = {};
	for (const [name, binding] of Object.entries(inputs))
		built[name] = buildAmountBinding(binding, owner);
	return { resolver, config: value.config, inputs: built };
}

function buildAccount(row: FinancialModelPreviewRow): BackendAccount {
	const owner = `Account "${row.id}" in the selected file`;
	const record: Record<string, unknown> = row;
	const kindValue = record.kind;
	if (
		typeof kindValue !== "string" ||
		!(Object.values(AccountKindValues) as string[]).includes(kindValue)
	)
		constructionError(`${owner} does not declare a valid kind.`);
	const kind = kindValue as AccountKind;
	const displayBasisValue = record.displayBasis;
	// An absent display basis defaults on the server to "available";
	// omitting it here keeps that default. A present but unknown basis is
	// rejected at construction, matching the server validation that runs
	// before any normalization.
	let displayBasis: AccountDisplayBasisType | undefined;
	if (displayBasisValue !== undefined && displayBasisValue !== null) {
		if (
			typeof displayBasisValue !== "string" ||
			!(Object.values(AccountDisplayBasis) as string[]).includes(
				displayBasisValue,
			)
		)
			constructionError(`${owner} has an invalid display basis.`);
		displayBasis = displayBasisValue as AccountDisplayBasisType;
	}
	let display: BackendAccount["display"];
	if (record.display !== undefined) {
		if (!isRecord(record.display))
			constructionError(`${owner} has an invalid display.`);
		const componentsValue = record.display.components;
		if (
			componentsValue !== undefined &&
			componentsValue !== null &&
			!Array.isArray(componentsValue)
		)
			constructionError(`${owner} has an invalid display.`);
		display = {
			components:
				componentsValue === undefined || componentsValue === null
					? null
					: (componentsValue as unknown[]).map((component) => {
							if (!isRecord(component))
								constructionError(`${owner} has an invalid display.`);
							return {
								accountId: requiredStringField(component, "accountId", owner),
								role: requiredStringField(component, "role", owner),
							};
						}),
			interestScheduleId: requiredStringField(
				record.display,
				"interestScheduleId",
				owner,
			),
			name: requiredStringField(record.display, "name", owner),
			paymentScheduleId: requiredStringField(
				record.display,
				"paymentScheduleId",
				owner,
			),
		};
	}
	return {
		id: row.id,
		name: row.name,
		enabled: row.enabled,
		kind,
		...(displayBasis === undefined ? {} : { displayBasis }),
		...(display === undefined ? {} : { display }),
		color: nullableStringField(record, "color", owner),
		minBalance: nullableNumberField(record, "minBalance", owner),
		maxBalance: nullableNumberField(record, "maxBalance", owner),
		statementClosingDay: nullableNumberField(
			record,
			"statementClosingDay",
			owner,
		),
		statementClosingDaySource: nullableStringField(
			record,
			"statementClosingDaySource",
			owner,
		),
		kindSource: nullableStringField(record, "kindSource", owner),
	};
}

function buildCheckpoint(
	row: FinancialModelPreviewCheckpointRow,
): BackendCheckpoint {
	// The preview checks only the three required fields; the optional
	// availableBalance and source ride along when the file carries them.
	const extras = row as FinancialModelPreviewCheckpointRow & {
		availableBalance?: unknown;
		source?: unknown;
	};
	const checkpoint: BackendCheckpoint = {
		AccountId: row.AccountId,
		Balance: row.Balance,
		observedAt: row.observedAt,
	};
	if (extras.availableBalance !== undefined) {
		if (!finiteNumber(extras.availableBalance))
			constructionError(
				`Checkpoint for account "${row.AccountId}" in the selected file has an invalid availableBalance.`,
			);
		checkpoint.availableBalance = extras.availableBalance;
	}
	if (extras.source !== undefined) {
		if (typeof extras.source !== "string")
			constructionError(
				`Checkpoint for account "${row.AccountId}" in the selected file has an invalid source.`,
			);
		checkpoint.source = extras.source;
	}
	return checkpoint;
}

function buildTransaction(row: FinancialModelPreviewRow): BackendTransaction {
	const owner = `Transaction "${row.id}" in the selected file`;
	const record: Record<string, unknown> = row;
	let claim: BackendTransaction["claim"];
	if (record.claim !== undefined && record.claim !== null) {
		if (!isRecord(record.claim))
			constructionError(`${owner} has an invalid claim.`);
		claim = {
			occurrenceDate: requiredStringField(
				record.claim,
				"occurrenceDate",
				owner,
			),
			scheduleId: requiredStringField(record.claim, "scheduleId", owner),
		};
	}
	const transaction: BackendTransaction = {
		id: row.id,
		name: row.name,
		enabled: row.enabled,
		amount: buildAmount(record.amount, owner),
		destinations: stringArrayField(record, "destinations", owner),
		sourceAccountId: nullableStringField(record, "sourceAccountId", owner),
		postedTime: numberFieldWithDefault(record, "postedTime", owner, 0),
		transactionTime: numberFieldWithDefault(
			record,
			"transactionTime",
			owner,
			0,
		),
	};
	if (record.executionOrder !== undefined) {
		if (!finiteNumber(record.executionOrder))
			constructionError(`${owner} has an invalid executionOrder.`);
		transaction.executionOrder = record.executionOrder as number;
	}
	if (record.source !== undefined) {
		if (typeof record.source !== "string")
			constructionError(`${owner} has an invalid source.`);
		transaction.source = record.source as string;
	}
	if (record.pending !== undefined) {
		if (typeof record.pending !== "boolean")
			constructionError(`${owner} has an invalid pending.`);
		transaction.pending = record.pending;
	}
	if (record.void !== undefined) {
		if (typeof record.void !== "boolean")
			constructionError(`${owner} has an invalid void.`);
		transaction.void = record.void;
	}
	if (claim !== undefined) transaction.claim = claim;
	else if (record.claim === null) transaction.claim = null;
	return transaction;
}

function buildSchedule(row: FinancialModelPreviewRow): BackendSchedule {
	const owner = `Schedule "${row.id}" in the selected file`;
	const record: Record<string, unknown> = row;
	if (!isRecord(record.recurrence))
		constructionError(`${owner} must declare a recurrence.`);
	const recurrenceRecord = record.recurrence;
	const unitValue = recurrenceRecord.unit;
	if (
		typeof unitValue !== "string" ||
		!(Object.values(RecurrenceUnit) as string[]).includes(unitValue)
	)
		constructionError(`${owner} has an invalid recurrence unit.`);
	const weekdaysValue = recurrenceRecord.weekdays;
	let weekdays: number[] | null = null;
	if (weekdaysValue !== undefined && weekdaysValue !== null) {
		if (!Array.isArray(weekdaysValue) || !weekdaysValue.every(finiteNumber))
			constructionError(`${owner} has invalid recurrence weekdays.`);
		weekdays = [...(weekdaysValue as number[])];
	}
	const monthlyModeValue = recurrenceRecord.monthlyMode;
	let monthlyMode: Recurrence["monthlyMode"];
	if (monthlyModeValue !== undefined && monthlyModeValue !== null) {
		if (
			typeof monthlyModeValue !== "string" ||
			!(Object.values(RecurrenceMonthlyMode) as string[]).includes(
				monthlyModeValue,
			)
		)
			constructionError(`${owner} has an invalid recurrence monthlyMode.`);
		monthlyMode = monthlyModeValue as NonNullable<Recurrence["monthlyMode"]>;
	}
	const recurrence: Recurrence = {
		unit: unitValue as Recurrence["unit"],
		// An absent interval decodes to zero on the server, which its
		// validation rejects; the file must declare the cadence.
		interval: requiredNumberField(recurrenceRecord, "interval", owner),
		weekdays,
		...(monthlyMode === undefined ? {} : { monthlyMode }),
	};
	return {
		id: row.id,
		name: row.name,
		enabled: row.enabled,
		amount: buildAmount(record.amount, owner),
		recurrence,
		destinations: stringArrayField(record, "destinations", owner),
		sourceAccountId: nullableStringField(record, "sourceAccountId", owner),
		annualCap: nullableNumberField(record, "annualCap", owner),
		endDate: nullableStringField(record, "endDate", owner),
		priority: numberFieldWithDefault(record, "priority", owner, 0),
		startDate: requiredStringField(record, "startDate", owner),
	};
}

function buildEvaluations(preview: FinancialModelPreview): EvaluationTables {
	const tables = {} as EvaluationTables;
	const out = tables as unknown as Record<string, unknown>;
	for (const kind of EVALUATION_KINDS) {
		const rows = preview.evaluations[kind] ?? [];
		out[kind] = rows.map((row) => {
			if (!isRecord(row))
				constructionError(
					`An evaluation row in the selected file is not an object.`,
				);
			// Evaluation rows are the file's own documents; the per-kind
			// server parsers validate their configs on import, exactly as
			// reference validation stays server-side.
			return { ...row } as EvaluationInstance;
		});
	}
	return tables;
}

function buildPaymentTerms(preview: FinancialModelPreview) {
	const value = preview.paymentTerms;
	if (value === undefined || value === null) return undefined;
	if (!Array.isArray(value))
		constructionError("The selected file has invalid payment terms.");
	return value.map((term) => {
		if (!isRecord(term))
			constructionError("The selected file has invalid payment terms.");
		const built: NonNullable<FinancialModel["paymentTerms"]>[number] = {
			accountId: requiredStringField(term, "accountId", "A payment term"),
			dueDay: numberFieldWithDefault(term, "dueDay", "A payment term", 0),
			minimumFixed: numberFieldWithDefault(
				term,
				"minimumFixed",
				"A payment term",
				0,
			),
		};
		if (term.minimumPercent !== undefined) {
			if (!finiteNumber(term.minimumPercent))
				constructionError("A payment term has an invalid minimumPercent.");
			built.minimumPercent = term.minimumPercent as number;
		}
		return built;
	});
}

function buildPlannedPurchases(preview: FinancialModelPreview) {
	const value = preview.plannedPurchases;
	if (value === undefined || value === null) return undefined;
	if (!Array.isArray(value))
		constructionError("The selected file has invalid planned purchases.");
	return value.map((purchase) => {
		if (!isRecord(purchase))
			constructionError("The selected file has invalid planned purchases.");
		const owner = "A planned purchase in the selected file";
		return {
			id: requiredStringField(purchase, "id", owner),
			name: requiredStringField(purchase, "name", owner),
			cost: numberFieldWithDefault(purchase, "cost", owner, 0),
			earliestDate: requiredStringField(purchase, "earliestDate", owner),
			enabled:
				typeof purchase.enabled === "boolean"
					? purchase.enabled
					: constructionError(`${owner} must declare enabled.`),
			priority: numberFieldWithDefault(purchase, "priority", owner, 0),
			fundingAccountId: nullableStringField(
				purchase,
				"fundingAccountId",
				owner,
			),
			setAsidePerPaycheck: nullableNumberField(
				purchase,
				"setAsidePerPaycheck",
				owner,
			),
		} satisfies BackendPlannedPurchase;
	});
}

/**
 * Construct a full financial model from a checked preview, explicitly and
 * only at the server-import point. Missing nullable fields take the
 * server's null defaults, missing evaluation tables and schedules become
 * empty lists, and rows that cannot form a complete model (an account
 * without a valid kind, a transaction without an amount) are rejected
 * here instead of passing as complete. Reference validation stays with
 * the server, and authoritative state arrives via the reload that follows
 * a successful import.
 */
export function toFinancialModel(
	preview: FinancialModelPreview,
): FinancialModel | ModelImportError {
	try {
		const paymentTerms = buildPaymentTerms(preview);
		const plannedPurchases = buildPlannedPurchases(preview);
		return {
			sourcePath: preview.sourcePath,
			accounts: preview.accounts.map(buildAccount),
			checkpoints: preview.checkpoints.map(buildCheckpoint),
			evaluations: buildEvaluations(preview),
			transactions: preview.transactions.map(buildTransaction),
			schedules: (preview.schedules ?? []).map(buildSchedule),
			...(paymentTerms === undefined ? {} : { paymentTerms }),
			...(plannedPurchases === undefined ? {} : { plannedPurchases }),
		};
	} catch (cause) {
		if (cause instanceof ModelImportError) return cause;
		return new ModelImportError({
			detail:
				"The selected file could not be read as a complete financial model.",
			cause,
		});
	}
}

export async function readImportFile({
	file,
	oversizedMessage,
}: {
	file: Pick<File, "size" | "text">;
	oversizedMessage: string;
}): Promise<string | ModelImportError> {
	if (file.size > MAX_IMPORT_BYTES)
		return new ModelImportError({ detail: oversizedMessage });
	return file.text().catch(
		(cause) =>
			new ModelImportError({
				detail: "The selected file could not be read.",
				cause,
			}),
	);
}
