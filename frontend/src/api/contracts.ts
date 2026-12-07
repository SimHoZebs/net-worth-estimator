/**
 * Client view of the server payloads.
 *
 * Every server shape below is an alias over `./generated/model/...`, rebuilt
 * from the committed OpenAPI snapshot by `api:generate`. The narrowings keep
 * the shapes the UI already consumes: generated nullable arrays become
 * non-null where the UI treats absence as an empty list, generated `string`
 * enums become the client unions, and generated optional fields that the
 * hand-written client types declared required stay required here.
 *
 * Nullability decisions (applied at every call site through the adapters at
 * the bottom of this file):
 *
 * - A generated `null` array means "no rows of this kind". The client alias
 *   keeps the non-null array the UI expects and the adapter maps a client
 *   `undefined` optional array back to generated `null`, never to `[]`.
 * - A generated `null` scalar where the client used `null` too (account
 *   colors, funding account, balance bounds) is carried through unchanged.
 * - A client `null` for a generated optional scalar (recipe summary/whenUse)
 *   is sent as `undefined`: omitted means "not set", not an empty string.
 * - Generated `inputs` is required; a client that omits it means "no named
 *   inputs" and becomes `{}`. Position accounts are a display list, so a
 *   generated `null` there becomes `[]`.
 *
 * Values the server does not own (Huma metadata, sentinels, problem details)
 * remain declared here.
 */

import { isRecord } from "../domain/guards.ts";
import { EvaluationDiagnosticSeverity } from "./generated/model/index.ts";
import type {
	Account as GeneratedAccount,
	AccountDisplayBasis as GeneratedAccountDisplayBasis,
	AccountKind as GeneratedAccountKind,
	AccountSnapshotWire as GeneratedAccountSnapshot,
	AmountFieldSpec as GeneratedAmountFieldSpec,
	AmountInputBinding as GeneratedAmountInputBinding,
	AmountPreset as GeneratedAmountPreset,
	Checkpoint as GeneratedCheckpoint,
	CurrentPosition as GeneratedCurrentPosition,
	DeterministicOutputBody as GeneratedDeterministicOutputBody,
	EvaluationDiagnostic as GeneratedEvaluationDiagnostic,
	EvaluationResultTablesAccountBalanceItem as GeneratedAccountBalanceResult,
	EvaluationResultTablesCycleFulfillmentItem as GeneratedCycleFulfillmentResult,
	EvaluationResultTablesFinancialIndependenceItem as GeneratedFinancialIndependenceResult,
	EvaluationResultTablesFinancialIndependenceItemStatus as GeneratedEvaluationResultStatus,
	EvaluationResultTablesNetWorthThresholdItem as GeneratedNetWorthThresholdResult,
	EvaluationResultTablesTransactionFulfillmentItem as GeneratedTransactionFulfillmentResult,
	EvaluationTables as GeneratedEvaluationTables,
	EvaluationTablesAccountBalanceItem as GeneratedAccountBalanceEvaluation,
	EvaluationTablesCycleFulfillmentItem as GeneratedCycleFulfillmentEvaluation,
	EvaluationTablesFinancialIndependenceItem as GeneratedFinancialIndependenceEvaluation,
	EvaluationTablesNetWorthThresholdItem as GeneratedNetWorthThresholdEvaluation,
	EvaluationTablesTransactionFulfillmentItem as GeneratedTransactionFulfillmentEvaluation,
	FinancialModel as GeneratedFinancialModel,
	FinancialModelResponse as GeneratedFinancialModelResponse,
	FundingGapEvidence as GeneratedFundingGapEvidence,
	FundingGapLedgerEntry as GeneratedFundingGapLedgerEntry,
	TransactionAccountDeltaWire as GeneratedTransactionAccountDelta,
	ModelValidationIssue as GeneratedModelValidationIssue,
	PaymentTerms as GeneratedPaymentTerms,
	PlannedPurchase as GeneratedPlannedPurchase,
	PositionRequestBody as GeneratedPositionRequestBody,
	ProjectionAccountSummary as GeneratedProjectionAccountSummary,
	ProjectionRequestBody as GeneratedProjectionRequestBody,
	ProjectionResult as GeneratedProjectionResult,
	ProjectionResultMilestonesStruct as GeneratedProjectionMilestones,
	ProjectionResultSummaryStruct as GeneratedProjectionSummary,
	ProjectionResultTimelineStruct as GeneratedProjectionTimeline,
	ProjectionResultTotalsStruct as GeneratedProjectionTotals,
	ProjectionRowWire as GeneratedProjectionRow,
	ProjectionRuntimeSettings as GeneratedProjectionRuntimeSettings,
	Recurrence as GeneratedRecurrence,
	RecurrenceMonthlyMode as GeneratedRecurrenceMonthlyMode,
	RecurrenceUnit as GeneratedRecurrenceUnit,
	SafeSpendingBody as GeneratedSafeSpendingBody,
	SafeSpendingSettings as GeneratedSafeSpendingSettings,
	Schedule as GeneratedSchedule,
	StatusOutputBody as GeneratedStatusOutputBody,
	StochasticConfig as GeneratedStochasticConfig,
	SyncError as GeneratedSyncError,
	Transaction as GeneratedTransaction,
	TransactionAmountResolution as GeneratedTransactionAmountResolution,
	TransactionAmountResolutionConfig as GeneratedTransactionAmountResolutionConfig,
	TransactionAmountResolutionInputs as GeneratedTransactionAmountResolutionInputs,
	TransactionClaim as GeneratedTransactionClaim,
	TransactionEventWire as GeneratedTransactionEvent,
	TransactionFulfillment as GeneratedTransactionFulfillment,
	TransactionOrigin as GeneratedTransactionOrigin,
} from "./generated/model/index.ts";

// Client-owned value types.

export type IsoDate = string;

export type JsonPrimitive = string | number | boolean | null;
export type JsonValue = JsonPrimitive | JsonObject | JsonValue[];
export interface JsonObject {
	[key: string]: JsonValue;
}

export interface HumaLink {
	href: string;
	[key: string]: JsonValue | undefined;
}
export type HumaLinks =
	| HumaLink[]
	| Record<string, HumaLink | HumaLink[] | undefined>;

export interface HumaMetadata {
	$schema?: string;
	links?: HumaLinks;
	_links?: HumaLinks;
}

export interface ProblemDetails extends HumaMetadata {
	type?: string;
	code?: string;
	title?: string;
	status?: number;
	detail?: string;
	instance?: string;
	[key: string]: unknown;
}

export const NO_FLOOR_SENTINEL = -10_000_000_000_000;
export const NO_CEILING_SENTINEL = 10_000_000_000_000;

// Server payloads, derived from the generated model.

export type AccountKind = GeneratedAccountKind;
export type AccountDisplayBasis = GeneratedAccountDisplayBasis;

export type BackendAccount = Omit<GeneratedAccount, "kind" | "displayBasis"> & {
	kind: AccountKind;
	/** Owner-facing current-balance basis: available (default) or posted. */
	displayBasis?: AccountDisplayBasis;
};
export type Account = BackendAccount;

export type BackendCheckpoint = GeneratedCheckpoint;
export type Checkpoint = BackendCheckpoint;

/** Wire union: a literal number or a provider with an argument object. */
export type AmountInputBinding = GeneratedAmountInputBinding;

export type ExpressionAmountConfig = JsonObject & { expression: string };

export type TransactionAmountResolution = Omit<
	GeneratedTransactionAmountResolution,
	"config" | "inputs"
> & {
	config: JsonValue;
	inputs?: Record<string, AmountInputBinding> | null;
};

export type AmountFieldSpec = GeneratedAmountFieldSpec;

/** Client-owned template copy; the server exposes wiring, not display words. */
export interface AmountTemplate {
	id: string;
	label: string;
	summary?: string;
	resolver?: string;
	whenToUse?: string;
	amount?: TransactionAmountResolution;
}

export type AmountPreset = Omit<
	GeneratedAmountPreset,
	"amount" | "summary" | "whenUse"
> & {
	amount: TransactionAmountResolution;
	summary?: string | null;
	whenUse?: string | null;
};

export type Frequency = "daily" | "weekly" | "monthly" | "quarterly" | "annual";

export type RecurrenceUnit = GeneratedRecurrenceUnit;

export type RecurrenceMonthlyMode = GeneratedRecurrenceMonthlyMode;

export type BackendRecurrence = Omit<
	GeneratedRecurrence,
	"unit" | "monthlyMode"
> & {
	unit: RecurrenceUnit;
	monthlyMode?: RecurrenceMonthlyMode | null;
};
export type Recurrence = BackendRecurrence;

export type BackendPlannedPurchase = Omit<
	GeneratedPlannedPurchase,
	"fundingAccountId"
> & {
	fundingAccountId: string | null;
};

export type TransactionClaim = GeneratedTransactionClaim;

export type BackendTransaction = Omit<
	GeneratedTransaction,
	"amount" | "claim"
> & {
	amount: TransactionAmountResolution;
	claim?: TransactionClaim | null;
};
export type Transaction = BackendTransaction;

export type BackendSchedule = Omit<
	GeneratedSchedule,
	"amount" | "recurrence"
> & {
	amount: TransactionAmountResolution;
	recurrence: BackendRecurrence;
};
export type Schedule = BackendSchedule;

/** Every evaluation kind, in wire order. The one frontend kind list: table
 * adapters and normalizers loop over it instead of naming each kind. */
export const EVALUATION_KINDS = [
	"financialIndependence",
	"netWorthThreshold",
	"accountBalance",
	"transactionFulfillment",
	"cycleFulfillment",
] as const;

export type EvaluationKind = (typeof EVALUATION_KINDS)[number];

/** Generated per-kind evaluation instances, used directly with no mirror. */
export type FinancialIndependenceEvaluation =
	GeneratedFinancialIndependenceEvaluation;
export type NetWorthThresholdEvaluation = GeneratedNetWorthThresholdEvaluation;
export type AccountBalanceEvaluation = GeneratedAccountBalanceEvaluation;
export type TransactionFulfillmentEvaluation =
	GeneratedTransactionFulfillmentEvaluation;
export type CycleFulfillmentEvaluation = GeneratedCycleFulfillmentEvaluation;

export type EvaluationInstance =
	| FinancialIndependenceEvaluation
	| NetWorthThresholdEvaluation
	| AccountBalanceEvaluation
	| TransactionFulfillmentEvaluation
	| CycleFulfillmentEvaluation;

/** Saved evaluation tables. A generated null table means no rows of that
 * kind and is normalized to an empty list at the summary and row-query
 * boundaries, so consumers read plain arrays. */
export interface EvaluationTables {
	financialIndependence: FinancialIndependenceEvaluation[];
	netWorthThreshold: NetWorthThresholdEvaluation[];
	accountBalance: AccountBalanceEvaluation[];
	transactionFulfillment: TransactionFulfillmentEvaluation[];
	cycleFulfillment: CycleFulfillmentEvaluation[];
}

export type BackendPaymentTerms = GeneratedPaymentTerms;

export type FinancialModel = Omit<
	GeneratedFinancialModel,
	| "accounts"
	| "checkpoints"
	| "evaluations"
	| "paymentTerms"
	| "plannedPurchases"
	| "schedules"
	| "transactions"
> & {
	sourcePath: string;
	accounts: BackendAccount[];
	checkpoints: BackendCheckpoint[];
	evaluations: EvaluationTables;
	transactions: BackendTransaction[];
	schedules: BackendSchedule[];
	paymentTerms?: BackendPaymentTerms[];
	plannedPurchases?: BackendPlannedPurchase[];
};

export type ProjectionRuntimeSettings = GeneratedProjectionRuntimeSettings;

export type ModelValidationIssue = Omit<
	GeneratedModelValidationIssue,
	"path"
> & {
	path: JsonValue[];
};

export type AccountSnapshot = GeneratedAccountSnapshot;

export type ProjectionRow = Omit<GeneratedProjectionRow, "accountSnapshots"> & {
	accountSnapshots: AccountSnapshot[];
};

export type ProjectionAccountSummary = GeneratedProjectionAccountSummary;
export type TransactionOrigin = GeneratedTransactionOrigin;
export type TransactionAccountDelta = GeneratedTransactionAccountDelta;
export type TransactionFulfillment = GeneratedTransactionFulfillment;

export type TransactionEvent = Omit<
	GeneratedTransactionEvent,
	"accountDeltas" | "bindingConstraints" | "fundingGap"
> & {
	accountDeltas: TransactionAccountDelta[] | null;
	bindingConstraints?: JsonValue[];
	fundingGap?: FundingGapEvidence | null;
};

export type FundingGapLedgerEntry = GeneratedFundingGapLedgerEntry;

export type FundingGapEvidence = Omit<
	GeneratedFundingGapEvidence,
	"entries"
> & {
	entries: FundingGapLedgerEntry[];
};

export type ProjectionTimeline = Omit<GeneratedProjectionTimeline, "rows"> & {
	rows: ProjectionRow[];
};
export type ProjectionTotals = GeneratedProjectionTotals;
export type ProjectionMilestones = GeneratedProjectionMilestones;
export type ProjectionSummary = GeneratedProjectionSummary;

export type EvaluationResultStatus = GeneratedEvaluationResultStatus;

const EvaluationResultStatusValues = {
	satisfied: "satisfied",
	"not-satisfied": "not-satisfied",
	warning: "warning",
	indeterminate: "indeterminate",
} as const;

export type EvaluationDiagnostic = Omit<
	GeneratedEvaluationDiagnostic,
	"relatedAccountIds" | "relatedTransactionIds"
> & {
	relatedAccountIds?: string[];
	relatedTransactionIds?: string[];
};

/** Generated per-kind envelopes. Normalization turns a null diagnostics
 * table into an empty list; deterministic and probabilistic payloads keep
 * their generated per-kind shapes. */
type NormalizedEnvelope<Item> = Omit<Item, "diagnostics"> & {
	diagnostics: EvaluationDiagnostic[];
};

export type FinancialIndependenceEnvelope = NormalizedEnvelope<
	GeneratedFinancialIndependenceResult
>;
export type NetWorthThresholdEnvelope = NormalizedEnvelope<
	GeneratedNetWorthThresholdResult
>;
export type AccountBalanceEnvelope = NormalizedEnvelope<
	GeneratedAccountBalanceResult
>;
export type TransactionFulfillmentEnvelope = NormalizedEnvelope<
	GeneratedTransactionFulfillmentResult
>;
export type CycleFulfillmentEnvelope = NormalizedEnvelope<
	GeneratedCycleFulfillmentResult
>;

export type EvaluationResultEnvelope =
	| FinancialIndependenceEnvelope
	| NetWorthThresholdEnvelope
	| AccountBalanceEnvelope
	| TransactionFulfillmentEnvelope
	| CycleFulfillmentEnvelope;

export interface EvaluationResultTables {
	financialIndependence: FinancialIndependenceEnvelope[];
	netWorthThreshold: NetWorthThresholdEnvelope[];
	accountBalance: AccountBalanceEnvelope[];
	transactionFulfillment: TransactionFulfillmentEnvelope[];
	cycleFulfillment: CycleFulfillmentEnvelope[];
}

/** Generated per-kind result payloads, read directly by the outcome mappers. */
export type { ReachedDateProbabilisticResult } from "./generated/model/reachedDateProbabilisticResult.ts";
export type { ReachedDatePathResult } from "./generated/model/reachedDatePathResult.ts";
export type { FIAnalysisResult } from "./generated/model/fIAnalysisResult.ts";
export type { FIProbabilisticResult } from "./generated/model/fIProbabilisticResult.ts";
export type { FIRow } from "./generated/model/fIRow.ts";
export type { FIRunOutcome } from "./generated/model/fIRunOutcome.ts";
export type { TransactionFulfillmentPathResult } from "./generated/model/transactionFulfillmentPathResult.ts";
export type { TransactionFulfillmentProbabilisticResult } from "./generated/model/transactionFulfillmentProbabilisticResult.ts";
export type { CycleFulfillmentPathResult } from "./generated/model/cycleFulfillmentPathResult.ts";
export type { CycleFulfillmentProbabilisticResult } from "./generated/model/cycleFulfillmentProbabilisticResult.ts";

export type ProjectionResult = Omit<
	GeneratedProjectionResult,
	"timeline" | "accountSummaries" | "evaluations" | "transactionEvents"
> & {
	timeline: ProjectionTimeline;
	accountSummaries: ProjectionAccountSummary[];
	totals: ProjectionTotals;
	milestones: ProjectionMilestones;
	summary: ProjectionSummary;
	evaluations: EvaluationResultTables;
	transactionEvents?: TransactionEvent[];
};

/** Row-backed projection request. The server owns the model and its
 * evaluations; the client sends only display timing and, optionally, which
 * saved evaluation instances to scope the calculation to. */
export type DeterministicProjectionRequest = Omit<
	GeneratedProjectionRequestBody,
	"model" | "overrides" | "settings" | "range"
> & {
	settings: ProjectionRuntimeSettings;
	range: { startDate?: string; endDate?: string };
};

export type DeterministicProjectionResponse = GeneratedDeterministicOutputBody;

export type ProjectionRequestBody = DeterministicProjectionRequest;

// SSE payloads and stochastic inputs are client-owned: the stream is untyped
// text and the generated client only declares the request and the base config.
// The range consumer reads only the run count and the financial independence
// envelopes, so the stream result type carries exactly those.

export type StochasticConfig = GeneratedStochasticConfig;

export interface StochasticProgress {
	fraction: number;
}

export interface StochasticProjectionResult {
	config: { runCount: number };
	evaluations: {
		financialIndependence: FinancialIndependenceEnvelope[];
	};
}

export type StochasticProjectionRequest = Omit<
	DeterministicProjectionRequest,
	"range"
> & {
	config: StochasticConfig;
};

export interface StochasticProjectionResponse {
	result?: StochasticProjectionResult | null;
	issues?: ModelValidationIssue[];
	error?: string;
}

export type ServerStatus = GeneratedStatusOutputBody;
export type SyncError = GeneratedSyncError;

export type FinancialModelResponse = Omit<
	GeneratedFinancialModelResponse,
	"model" | "issues" | "receiptLinks"
> & {
	model: FinancialModel | null;
	issues: ModelValidationIssue[];
	receiptLinks?: Record<string, string[]>;
};

export interface ProgressSSEData {
	progress: StochasticProgress;
}
export interface PartialSSEData {
	progress: StochasticProgress;
	partial: StochasticProjectionResult;
}
export interface ResultSSEData {
	result: StochasticProjectionResult;
}
export interface ErrorSSEData {
	error: string;
}
export type SafeSpendingSettings = Omit<
	GeneratedSafeSpendingSettings,
	"cardPayoffDay" | "savingsTarget" | "incomeScheduleIds"
> & {
	cardPayoffDay: number;
	savingsTarget: number;
	/** Null means automatic income; an explicit list (empty means none) is authoritative. */
	incomeScheduleIds: string[] | null;
};

// Typed adapters from the client view to the generated wire shapes. They are
// the only bridge between the two trees: every field is copied explicitly so
// a snapshot change fails at compile time instead of crossing a cast.

function generatedStringObject(
	value: JsonValue,
	field: string,
): GeneratedTransactionAmountResolutionConfig {
	if (typeof value !== "object" || value === null || Array.isArray(value))
		throw new Error(`${field} must be a JSON object.`);
	return value;
}

function toGeneratedResolutionInputs(
	inputs: Record<string, AmountInputBinding> | null | undefined,
): GeneratedTransactionAmountResolutionInputs {
	// AmountInputBinding is the generated union itself, so each binding already
	// has the exact wire shape; copying it again would only restate that union.
	const result: GeneratedTransactionAmountResolutionInputs = {};
	for (const [name, binding] of Object.entries(inputs ?? {}))
		result[name] = binding;
	return result;
}

export function toGeneratedAmountResolution(
	resolution: TransactionAmountResolution,
): GeneratedTransactionAmountResolution {
	return {
		resolver: resolution.resolver,
		config: generatedStringObject(resolution.config, "amount.config"),
		inputs: toGeneratedResolutionInputs(resolution.inputs),
	};
}

function toGeneratedRecurrence(
	recurrence: BackendRecurrence,
): GeneratedRecurrence {
	return {
		unit: recurrence.unit,
		interval: recurrence.interval,
		weekdays: recurrence.weekdays ?? null,
		monthlyMode: recurrence.monthlyMode ?? undefined,
	};
}

function toGeneratedPlannedPurchase(
	purchase: BackendPlannedPurchase,
): GeneratedPlannedPurchase {
	return {
		id: purchase.id,
		name: purchase.name,
		cost: purchase.cost,
		earliestDate: purchase.earliestDate,
		enabled: purchase.enabled,
		priority: purchase.priority,
		// null means "no funding account"; generated omits the field.
		fundingAccountId: purchase.fundingAccountId ?? undefined,
		setAsidePerPaycheck: purchase.setAsidePerPaycheck ?? null,
	};
}

export function toGeneratedEvaluationTables(
	tables: EvaluationTables,
): GeneratedEvaluationTables {
	const generated = {} as GeneratedEvaluationTables;
	for (const kind of EVALUATION_KINDS) {
		generated[kind] = (tables[kind] ?? []).map((row) => ({
			...row,
		})) as unknown as GeneratedEvaluationTables[typeof kind];
	}
	return generated;
}

function toGeneratedSchedule(schedule: BackendSchedule): GeneratedSchedule {
	return {
		id: schedule.id,
		name: schedule.name,
		sourceAccountId: schedule.sourceAccountId,
		destinations: schedule.destinations,
		amount: toGeneratedAmountResolution(schedule.amount),
		recurrence: toGeneratedRecurrence(schedule.recurrence),
		startDate: schedule.startDate,
		endDate: schedule.endDate,
		annualCap: schedule.annualCap,
		priority: schedule.priority,
		enabled: schedule.enabled,
	};
}

function toGeneratedTransaction(
	transaction: BackendTransaction,
): GeneratedTransaction {
	return {
		id: transaction.id,
		name: transaction.name,
		sourceAccountId: transaction.sourceAccountId,
		destinations: transaction.destinations,
		amount: toGeneratedAmountResolution(transaction.amount),
		postedTime: transaction.postedTime,
		transactionTime: transaction.transactionTime,
		claim: transaction.claim ?? undefined,
		executionOrder: transaction.executionOrder,
		enabled: transaction.enabled,
		source: transaction.source,
		pending: transaction.pending,
		void: transaction.void,
	};
}

export function toGeneratedFinancialModel(
	model: FinancialModel,
): GeneratedFinancialModel {
	return {
		sourcePath: model.sourcePath,
		accounts: model.accounts.map((account) => ({ ...account })),
		checkpoints: model.checkpoints.map((checkpoint) => ({ ...checkpoint })),
		evaluations: toGeneratedEvaluationTables(model.evaluations),
		transactions: model.transactions.map(toGeneratedTransaction),
		schedules: model.schedules.map(toGeneratedSchedule),
		paymentTerms: model.paymentTerms ?? null,
		plannedPurchases:
			model.plannedPurchases?.map(toGeneratedPlannedPurchase) ?? null,
	};
}

export function toGeneratedProjectionRuntimeSettings(
	settings: ProjectionRuntimeSettings,
): GeneratedProjectionRuntimeSettings {
	return {
		fallbackProjectionStartDate: settings.fallbackProjectionStartDate,
		horizonYears: settings.horizonYears,
		...(settings.evaluationIds == null
			? {}
			: { evaluationIds: [...settings.evaluationIds] }),
	};
}

export function toGeneratedProjectionRequestBody(
	request: DeterministicProjectionRequest,
): GeneratedProjectionRequestBody {
	return {
		settings: toGeneratedProjectionRuntimeSettings(request.settings),
		range: {
			startDate: request.range.startDate,
			endDate: request.range.endDate,
		},
	};
}

export function toGeneratedAmountPreset(
	preset: AmountPreset,
): GeneratedAmountPreset {
	return {
		id: preset.id,
		name: preset.name,
		label: preset.label,
		summary: preset.summary ?? undefined,
		whenUse: preset.whenUse ?? undefined,
		amount: toGeneratedAmountResolution(preset.amount),
		enabled: preset.enabled,
	};
}

export function toGeneratedSafeSpendingBody(
	settings: SafeSpendingSettings,
): GeneratedSafeSpendingBody {
	return {
		cardAccountIds: settings.cardAccountIds,
		incomeScheduleIds: settings.incomeScheduleIds,
		cardPayoffDay: settings.cardPayoffDay,
		savingsTarget: settings.savingsTarget,
		cashAccountIds: settings.cashAccountIds,
		billScheduleIds: settings.billScheduleIds,
	};
}

export function generatedPositionRequest(
	asOfDate: string,
): GeneratedPositionRequestBody {
	return { asOfDate };
}

export function normalizeCurrentPosition(
	result: GeneratedCurrentPosition,
): import("../api/position.ts").CurrentPosition {
	return {
		asOfDate: result.asOfDate,
		netWorth: result.netWorth,
		// A null account list means no positions were reported; the dialog
		// renders it exactly like an empty list.
		accounts: result.accounts ?? [],
	};
}

// Generated responses are parsed JSON, but the generated types widen JSON to
// `unknown`. These readers check each value before handing it to the UI, so
// no unchecked assertion is needed to cross back to the client view.

function asJsonValue(value: unknown, field: string): JsonValue {
	if (
		value === null ||
		typeof value === "string" ||
		typeof value === "number" ||
		typeof value === "boolean"
	)
		return value;
	if (Array.isArray(value))
		return value.map((item, index) => asJsonValue(item, `${field}[${index}]`));
	if (isRecord(value)) {
		const result: JsonObject = {};
		for (const [key, item] of Object.entries(value))
			result[key] = asJsonValue(item, `${field}.${key}`);
		return result;
	}
	throw new Error(`The server returned an invalid ${field} value.`);
}

/** Generated enums are the only accepted values at a payload boundary. */
function generatedEnum<T extends Record<string, string>>(
	value: unknown,
	values: T,
	field: string,
): T[keyof T] {
	if (
		typeof value === "string" &&
		(Object.values(values) as string[]).includes(value)
	)
		return value as T[keyof T];
	throw new Error(`The server returned an invalid ${field}.`);
}

function diagnosticIds(value: unknown): string[] | undefined {
	if (value === null || value === undefined) return undefined;
	if (!Array.isArray(value) || value.some((id) => typeof id !== "string"))
		throw new Error("The server returned an invalid evaluation diagnostic.");
	return [...value];
}

function normalizeDiagnostic(value: unknown): EvaluationDiagnostic {
	if (
		!isRecord(value) ||
		typeof value.code !== "string" ||
		typeof value.severity !== "string" ||
		typeof value.message !== "string" ||
		(value.date !== undefined && typeof value.date !== "string")
	)
		throw new Error("The server returned an invalid evaluation diagnostic.");
	return {
		code: value.code,
		severity: generatedEnum(
			value.severity,
			EvaluationDiagnosticSeverity,
			"evaluation diagnostic severity",
		),
		message: value.message,
		// Null related-id tables mean "none reported"; the client omits them.
		relatedAccountIds: diagnosticIds(value.relatedAccountIds),
		relatedTransactionIds: diagnosticIds(value.relatedTransactionIds),
	};
}

const ENVELOPE_ERROR =
	"The server returned an invalid evaluation result envelope.";

function payloadRecord(
	value: unknown,
): Record<string, unknown> | null {
	if (value === null) return null;
	if (isRecord(value)) return value;
	throw new Error(ENVELOPE_ERROR);
}

function optionalString(value: unknown): boolean {
	return value === undefined || value === null || typeof value === "string";
}

function optionalNumber(value: unknown): boolean {
	return (
		value === undefined ||
		value === null ||
		(typeof value === "number" && Number.isFinite(value))
	);
}

function optionalBoolean(value: unknown): boolean {
	return value === undefined || typeof value === "boolean";
}

/** Envelope shell shared by every kind: identity, backend status, payload
 * presence and diagnostics. Payload field checks stay with each kind. */
function envelopeShell(value: unknown) {
	if (
		!isRecord(value) ||
		typeof value.instanceId !== "string" ||
		typeof value.status !== "string" ||
		!Object.hasOwn(value, "deterministic") ||
		!Object.hasOwn(value, "probabilistic") ||
		(value.diagnostics !== null &&
			value.diagnostics !== undefined &&
			!Array.isArray(value.diagnostics))
	)
		throw new Error(ENVELOPE_ERROR);
	return {
		instanceId: value.instanceId,
		status: generatedEnum(
			value.status,
			EvaluationResultStatusValues,
			"evaluation result status",
		),
		deterministic: payloadRecord(value.deterministic),
		probabilistic: payloadRecord(value.probabilistic),
		diagnostics: (value.diagnostics ?? []).map(normalizeDiagnostic),
	};
}

function checkReachedDate(
	deterministic: Record<string, unknown> | null,
	probabilistic: Record<string, unknown> | null,
): void {
	if (
		deterministic !== null &&
		(typeof deterministic.reached !== "boolean" ||
			!optionalString(deterministic.firstReachedDate))
	)
		throw new Error(ENVELOPE_ERROR);
	if (
		probabilistic !== null &&
		(typeof probabilistic.probability !== "number" ||
			!optionalString(probabilistic.p10ReachedDate) ||
			!optionalString(probabilistic.medianReachedDate) ||
			!optionalString(probabilistic.p90ReachedDate))
	)
		throw new Error(ENVELOPE_ERROR);
}

function checkFinancialIndependence(
	deterministic: Record<string, unknown> | null,
	probabilistic: Record<string, unknown> | null,
): void {
	if (deterministic !== null) {
		const milestones = deterministic.milestones;
		if (
			!isRecord(milestones) ||
			!optionalString(milestones.firstCoverageDate) ||
			!optionalString(milestones.firstSelfSustainingDate) ||
			(deterministic.rows !== undefined &&
				deterministic.rows !== null &&
				!Array.isArray(deterministic.rows)) ||
			(deterministic.runOutcomes !== undefined &&
				deterministic.runOutcomes !== null &&
				!Array.isArray(deterministic.runOutcomes))
		)
			throw new Error(ENVELOPE_ERROR);
	}
	if (
		probabilistic !== null &&
		(!optionalNumber(probabilistic.fiCycleSuccessProbability) ||
			!optionalString(probabilistic.selfSustainingDate) ||
			!optionalNumber(probabilistic.selfSustainingProbability))
	)
		throw new Error(ENVELOPE_ERROR);
}

function checkTransactionFulfillment(
	deterministic: Record<string, unknown> | null,
	probabilistic: Record<string, unknown> | null,
): void {
	if (
		deterministic !== null &&
		(!optionalString(deterministic.firstUnderfulfilledDate) ||
			!optionalNumber(deterministic.completionRate) ||
			!optionalNumber(deterministic.requestedAmount) ||
			!optionalNumber(deterministic.realizedAmount) ||
			!optionalNumber(deterministic.unfulfilledAmount))
	)
		throw new Error(ENVELOPE_ERROR);
	if (
		probabilistic !== null &&
		(!optionalNumber(probabilistic.fulfilledRunCount) ||
			!optionalNumber(probabilistic.fullFulfillmentProbability) ||
			!optionalNumber(probabilistic.runCount))
	)
		throw new Error(ENVELOPE_ERROR);
}

function checkCycleFulfillment(
	deterministic: Record<string, unknown> | null,
	probabilistic: Record<string, unknown> | null,
): void {
	if (
		deterministic !== null &&
		(!optionalBoolean(deterministic.withinBudget) ||
			!optionalNumber(deterministic.spent) ||
			!optionalNumber(deterministic.budget))
	)
		throw new Error(ENVELOPE_ERROR);
	if (
		probabilistic !== null &&
		(!optionalNumber(probabilistic.withinBudgetProbability) ||
			!optionalNumber(probabilistic.runCount))
	)
		throw new Error(ENVELOPE_ERROR);
}

function normalizeWithCheck<Item extends EvaluationResultEnvelope>(
	value: unknown,
	check: (
		deterministic: Record<string, unknown> | null,
		probabilistic: Record<string, unknown> | null,
	) => void,
): Item {
	const shell = envelopeShell(value);
	check(shell.deterministic, shell.probabilistic);
	return shell as unknown as Item;
}

/** One runtime boundary normalizer per kind, shared by deterministic JSON
 * and the SSE stream. Unknown kinds keep the shell check only. */
export function normalizeFinancialIndependenceEnvelope(
	value: unknown,
): FinancialIndependenceEnvelope {
	return normalizeWithCheck(value, checkFinancialIndependence);
}

const ENVELOPE_NORMALIZERS: Record<
	string,
	(value: unknown) => EvaluationResultEnvelope
> = {
	financialIndependence: normalizeFinancialIndependenceEnvelope,
	netWorthThreshold: (value) =>
		normalizeWithCheck<NetWorthThresholdEnvelope>(value, checkReachedDate),
	accountBalance: (value) =>
		normalizeWithCheck<AccountBalanceEnvelope>(value, checkReachedDate),
	transactionFulfillment: (value) =>
		normalizeWithCheck<TransactionFulfillmentEnvelope>(
			value,
			checkTransactionFulfillment,
		),
	cycleFulfillment: (value) =>
		normalizeWithCheck<CycleFulfillmentEnvelope>(value, checkCycleFulfillment),
};

function genericEnvelope(value: unknown): EvaluationResultEnvelope {
	const shell = envelopeShell(value);
	return shell as unknown as EvaluationResultEnvelope;
}

function requiredEnvelopes(
	table: Record<string, unknown>,
	key: string,
): EvaluationResultEnvelope[] {
	if (!Object.hasOwn(table, key))
		throw new Error(
			"The server returned an incomplete evaluation result table.",
		);
	const value = table[key];
	if (value === null) return [];
	if (!Array.isArray(value))
		throw new Error("The server returned an invalid evaluation result table.");
	const normalize = ENVELOPE_NORMALIZERS[key] ?? genericEnvelope;
	return value.map(normalize);
}

export function normalizeEvaluationResultTables(
	value: unknown,
): EvaluationResultTables {
	if (!isRecord(value))
		throw new Error("The server returned no evaluation result tables.");
	const tables = {} as EvaluationResultTables;
	for (const kind of EVALUATION_KINDS) {
		(tables as unknown as Record<string, unknown>)[kind] = requiredEnvelopes(value, kind);
	}
	// A synthetic or future kind still flows through the generic shell.
	for (const key of Object.keys(value)) {
		if ((EVALUATION_KINDS as readonly string[]).includes(key)) continue;
		const rows = requiredEnvelopes(value, key);
		(tables as unknown as Record<string, unknown>)[key] = rows;
	}
	return tables;
}

function normalizeFundingGapEvidence(
	event: GeneratedTransactionEvent,
): FundingGapEvidence | undefined {
	const evidence = event.fundingGap;
	if (evidence === undefined || evidence === null) return undefined;
	return {
		...evidence,
		entries: (evidence.entries ?? []).map((entry) => ({ ...entry })),
	};
}

function normalizeTransactionEvent(
	event: GeneratedTransactionEvent,
): TransactionEvent {
	return {
		date: event.date,
		sequence: event.sequence,
		origin: event.origin,
		requestedAmount: event.requestedAmount,
		realizedAmount: event.realizedAmount,
		accountDeltas: event.accountDeltas,
		bindingConstraints:
			event.bindingConstraints?.map((constraint, index) =>
				asJsonValue(constraint, `bindingConstraints[${index}]`),
			) ?? undefined,
		availableAmount: event.availableAmount,
		fulfillment: event.fulfillment,
		fundingGap: normalizeFundingGapEvidence(event),
	};
}

export function normalizeProjectionResult(
	result: GeneratedProjectionResult,
): ProjectionResult {
	return {
		timeline: {
			rows: (result.timeline.rows ?? []).map((row) => ({
				date: row.date,
				isHistorical: row.isHistorical,
				netWorth: row.netWorth,
				accountSnapshots: (row.accountSnapshots ?? []).map((snapshot) => ({
					accountId: snapshot.accountId,
					balance: snapshot.balance,
				})),
				externalInflowAmount: row.externalInflowAmount,
				externalOutflowAmount: row.externalOutflowAmount,
				internalTransferAmount: row.internalTransferAmount,
			})),
		},
		accountSummaries: result.accountSummaries ?? [],
		totals: result.totals,
		milestones: result.milestones,
		summary: result.summary,
		evaluations: normalizeEvaluationResultTables(result.evaluations),
		transactionEvents: result.transactionEvents?.map(normalizeTransactionEvent),
	};
}
