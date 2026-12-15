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
 * - Arrays are non-nullable on the wire: a client `undefined` optional
 *   array is sent as `[]`, and a read `null` (legacy payloads) decodes as
 *   `[]`. The few genuinely nullable arrays keep `null` semantics:
 *   destinations (null is the external counterparty), Safe Spending
 *   selection lists (null is automatic selection), and fulfillment
 *   `transactionIds` (null is all transactions).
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
import {
	AccountBalanceRowDisplayBasis,
	AccountBalanceRowKind,
	EvaluationDiagnosticSeverity,
	PlannedPurchaseDrawKind,
	PlannedPurchaseSummaryStatus,
	RecurrenceMonthlyMode as RecurrenceMonthlyModeValues,
	RecurrenceUnit as RecurrenceUnitValues,
	SafeSpendingBillStatus,
	SafeSpendingDueItemKind,
	SafeSpendingPaycheckStatementKind,
	ServedLoanTermsInterestFrequency,
	ServedLoanTermsPaymentFrequency,
	SpendingActivityRowCategory,
	SpendingActivityRowCategorySource,
	SpendingActivityRowDirection,
	SpendingActivityRowFlow,
	SpendingCategoryCategory,
	SpendingGroupGroup,
	SpendingRecurringChargeCategory,
	SpendingRecurringChargeCategorySource,
	SpendingReviewPeriodKind,
	TransactionRowCategory,
} from "./generated/model/index.ts";
import type {
	Account as GeneratedAccount,
	AccountBalanceRow as GeneratedAccountBalanceRow,
	AccountBalancesOutputBody as GeneratedAccountBalancesOutputBody,
	AccountDisplay as GeneratedAccountDisplay,
	AccountDisplayBasis as GeneratedAccountDisplayBasis,
	AccountKind as GeneratedAccountKind,
	AccountSnapshotWire as GeneratedAccountSnapshot,
	AmountFieldSpec as GeneratedAmountFieldSpec,
	AmountInputBinding as GeneratedAmountInputBinding,
	AmountPreset as GeneratedAmountPreset,
	Checkpoint as GeneratedCheckpoint,
	CheckpointListOutputBody as GeneratedCheckpointListOutputBody,
	CitySearchResult as GeneratedCitySearchResult,
	CurrentPosition as GeneratedCurrentPosition,
	DeterministicOutputBody as GeneratedDeterministicOutputBody,
	EvaluationDiagnostic as GeneratedEvaluationDiagnostic,
	EvaluationResultTablesAccountBalanceItem as GeneratedAccountBalanceResult,
	EvaluationResultTablesCycleFulfillmentItem as GeneratedCycleFulfillmentResult,
	EvaluationResultTablesFinancialIndependenceItem as GeneratedFinancialIndependenceResult,
	EvaluationResultTablesFinancialIndependenceItemStatus as GeneratedEvaluationResultStatus,
	EvaluationResultTablesNetWorthThresholdItem as GeneratedNetWorthThresholdResult,
	EvaluationResultTablesTransactionFulfillmentItem as GeneratedTransactionFulfillmentResult,
	EvaluationSummaryOutputBody as GeneratedEvaluationSummaryOutputBody,
	EvaluationTables as GeneratedEvaluationTables,
	EvaluationTablesAccountBalanceItem as GeneratedAccountBalanceEvaluation,
	EvaluationTablesAccountBalanceItemConfig as GeneratedAccountBalanceConfig,
	EvaluationTablesCycleFulfillmentItem as GeneratedCycleFulfillmentEvaluation,
	EvaluationTablesCycleFulfillmentItemConfig as GeneratedCycleFulfillmentConfig,
	EvaluationTablesFinancialIndependenceItem as GeneratedFinancialIndependenceEvaluation,
	EvaluationTablesFinancialIndependenceItemConfig as GeneratedFinancialIndependenceConfig,
	EvaluationTablesFinancialIndependenceItemConfigSourcesItem as GeneratedFinancialIndependenceSource,
	EvaluationTablesNetWorthThresholdItem as GeneratedNetWorthThresholdEvaluation,
	EvaluationTablesNetWorthThresholdItemConfig as GeneratedNetWorthThresholdConfig,
	EvaluationTablesTransactionFulfillmentItem as GeneratedTransactionFulfillmentEvaluation,
	EvaluationTablesTransactionFulfillmentItemConfig as GeneratedTransactionFulfillmentConfig,
	FIAssetContribution as GeneratedFIAssetContribution,
	FIAnalysisResult as GeneratedFIAnalysisResult,
	FIBalanceTrajectoryAccount as GeneratedFIBalanceTrajectoryAccount,
	FIBalanceTrajectoryPoint as GeneratedFIBalanceTrajectoryPoint,
	FIFirstShortfall as GeneratedFIFirstShortfall,
	FIMilestones as GeneratedFIMilestones,
	FIProbabilisticResult as GeneratedFIProbabilisticResult,
	FIRow as GeneratedFIRow,
	FIRunOutcome as GeneratedFIRunOutcome,
	FIWithdrawalSummary as GeneratedFIWithdrawalSummary,
	CycleFulfillmentPathResult as GeneratedCycleFulfillmentPathResult,
	ReachedDatePathResult as GeneratedReachedDatePathResult,
	TransactionFulfillmentPathResult as GeneratedTransactionFulfillmentPathResult,
	FinancialModel as GeneratedFinancialModel,
	FinancialModelResponse as GeneratedFinancialModelResponse,
	FinancialProfile as GeneratedFinancialProfile,
	FinancialProfileView as GeneratedFinancialProfileView,
	FundingGapEvidence as GeneratedFundingGapEvidence,
	FundingGapLedgerEntry as GeneratedFundingGapLedgerEntry,
	FundingGapLedgerEntryIconKind as GeneratedFundingGapLedgerEntryIconKind,
	TransactionAccountDeltaWire as GeneratedTransactionAccountDelta,
	Item as GeneratedCatalogItem,
	LikelyIncome as GeneratedLikelyIncome,
	ListPlannedPurchasesResponse as GeneratedListPlannedPurchasesResponse,
	LoanTermsInterestFrequency as GeneratedLoanTermsInterestFrequency,
	ModelValidationIssue as GeneratedModelValidationIssue,
	PaymentTerms as GeneratedPaymentTerms,
	PaymentTermsList as GeneratedPaymentTermsList,
	PlannedPurchase as GeneratedPlannedPurchase,
	ProfileCity as GeneratedProfileCity,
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
	SafeSpendingSummary as GeneratedSafeSpendingSummary,
	SafeSpendingSettings as GeneratedSafeSpendingSettings,
	Schedule as GeneratedSchedule,
	ScheduleListOutputBody as GeneratedScheduleListOutputBody,
	ScheduleRow as GeneratedScheduleRow,
	ServedLoanTerms as GeneratedServedLoanTerms,
	StatusOutputBody as GeneratedStatusOutputBody,
	StochasticConfig as GeneratedStochasticConfig,
	SyncError as GeneratedSyncError,
	SpendingActivity as GeneratedSpendingActivity,
	SpendingActivityRow as GeneratedSpendingActivityRow,
	SpendingReview as GeneratedSpendingReview,
	Transaction as GeneratedTransaction,
	TransactionCatalogOutputBody as GeneratedTransactionCatalogOutputBody,
	TransactionListOutputBody as GeneratedTransactionListOutputBody,
	TransactionRow as GeneratedTransactionRow,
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

export type Frequency = GeneratedLoanTermsInterestFrequency;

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

/**
 * Compile-time exhaustiveness in both directions between the client kind
 * tuple and the generated evaluation table keys: adding a kind to only one
 * side fails typecheck here instead of silently dropping its rows at import.
 * Type-only assertion; the runtime loop in `toGeneratedEvaluationTables`
 * keeps its forward-compatibility behavior for unknown kinds.
 */
type EvaluationKindsMatchGeneratedTables =
	Exclude<EvaluationKind, keyof GeneratedEvaluationTables> extends never
		? Exclude<keyof GeneratedEvaluationTables, EvaluationKind> extends never
			? true
			: never
		: never;
const evaluationKindsMatchGeneratedTables: EvaluationKindsMatchGeneratedTables = true;
void evaluationKindsMatchGeneratedTables;

/**
 * Parser-required evaluation config fields, narrowed client-side.
 *
 * The generated config schemas are deliberately relaxed (every field
 * optional) so the backend kind parsers in evaluation_config.go stay the
 * only validators; these aliases restore the fields each parser requires,
 * following the BackendRecurrence narrowing pattern above. A construction
 * that omits a required field now fails typecheck. Server-loaded partial
 * configs still load at runtime through the response path, where the
 * parsers default them; the generated response shapes remain the response
 * aliases below, so loading behavior is unchanged.
 */
export type FIPrincipalPolicy =
	| "allow-drawdown"
	| "preserve-nominal-principal"
	| "preserve-real-principal";
export type FIExpenseBasis =
	| "projection-start-purchasing-power"
	| "fi-date-dollars";

/** One FI funding source: the parser requires `included` and `type`, plus
 * `transactionId` for cashflow sources and `accountId` for asset sources. */
export type FinancialIndependenceSourceConfig =
	| (Omit<
			GeneratedFinancialIndependenceSource,
			"type" | "transactionId" | "accountId" | "withdrawalRateOverride"
	  > & {
			type: "cashflow";
			transactionId: string;
			included: boolean;
	  })
	| (Omit<
			GeneratedFinancialIndependenceSource,
			"type" | "transactionId" | "accountId" | "withdrawalRateOverride"
	  > & {
			type: "asset";
			accountId: string;
			included: boolean;
			withdrawalRateOverride?: number;
	  });

export type FinancialIndependenceConfig = Omit<
	GeneratedFinancialIndependenceConfig,
	| "minimumNetWorth"
	| "annualExpenseTarget"
	| "annualExpenseGrowthRate"
	| "withdrawalRate"
	| "evaluationYears"
	| "requiredConfidence"
	| "principalPolicy"
	| "annualExpenseTargetBasis"
	| "sources"
	| "continuingTransactionIds"
> & {
	minimumNetWorth: number;
	annualExpenseTarget: number;
	annualExpenseGrowthRate: number;
	withdrawalRate: number;
	evaluationYears: number;
	requiredConfidence: number;
	principalPolicy: FIPrincipalPolicy;
	annualExpenseTargetBasis?: FIExpenseBasis;
	sources: FinancialIndependenceSourceConfig[];
	continuingTransactionIds: string[];
};

export type NetWorthThresholdConfig = Omit<
	GeneratedNetWorthThresholdConfig,
	"target"
> & {
	target: number;
};

export type AccountBalanceConfig = Omit<
	GeneratedAccountBalanceConfig,
	"accountId" | "target"
> & {
	accountId: string;
	target: number;
};

/** The transaction fulfillment parser requires no fields: an absent or null
 * `transactionIds` is valid, so the generated shape already is the narrowed
 * construction shape. */
export type TransactionFulfillmentConfig =
	GeneratedTransactionFulfillmentConfig;

export type CycleFulfillmentConfig = Omit<
	GeneratedCycleFulfillmentConfig,
	"accountIds" | "statementDay" | "budget"
> & {
	accountIds: string[];
	statementDay: number;
	budget: number;
};

/** Per-kind evaluation instances with parser-required configs. */
export type FinancialIndependenceEvaluation = Omit<
	GeneratedFinancialIndependenceEvaluation,
	"config"
> & {
	config: FinancialIndependenceConfig;
};
export type NetWorthThresholdEvaluation = Omit<
	GeneratedNetWorthThresholdEvaluation,
	"config"
> & {
	config: NetWorthThresholdConfig;
};
export type AccountBalanceEvaluation = Omit<
	GeneratedAccountBalanceEvaluation,
	"config"
> & {
	config: AccountBalanceConfig;
};
export type TransactionFulfillmentEvaluation = Omit<
	GeneratedTransactionFulfillmentEvaluation,
	"config"
> & {
	config: TransactionFulfillmentConfig;
};
export type CycleFulfillmentEvaluation = Omit<
	GeneratedCycleFulfillmentEvaluation,
	"config"
> & {
	config: CycleFulfillmentConfig;
};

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
	accountDeltas: TransactionAccountDelta[];
	bindingConstraints?: JsonValue[];
	fundingGap?: FundingGapEvidence | null;
};

export type FundingGapLedgerEntry = GeneratedFundingGapLedgerEntry;

/**
 * Runtime icon-kind values, annotated over the generated union so a kind
 * the backend adds fails compilation here instead of being rejected at
 * runtime by the normalizer.
 */
const FundingGapLedgerEntryIconKindValues: Record<
	GeneratedFundingGapLedgerEntryIconKind,
	GeneratedFundingGapLedgerEntryIconKind
> = {
	income: "income",
	housing: "housing",
	groceries: "groceries",
	repair: "repair",
	transfer: "transfer",
	tax: "tax",
	other: "other",
};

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

/**
 * Runtime status values, annotated over the generated status union so a
 * status the backend adds fails compilation here (a missing key) instead of
 * being rejected at runtime by the normalizer, mirroring the generated
 * severity enum pattern.
 */
const EvaluationResultStatusValues: Record<
	GeneratedEvaluationResultStatus,
	GeneratedEvaluationResultStatus
> = {
	satisfied: "satisfied",
	"not-satisfied": "not-satisfied",
	warning: "warning",
	indeterminate: "indeterminate",
};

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

export type FinancialIndependenceEnvelope =
	NormalizedEnvelope<GeneratedFinancialIndependenceResult>;
export type NetWorthThresholdEnvelope =
	NormalizedEnvelope<GeneratedNetWorthThresholdResult>;
export type AccountBalanceEnvelope =
	NormalizedEnvelope<GeneratedAccountBalanceResult>;
export type TransactionFulfillmentEnvelope =
	NormalizedEnvelope<GeneratedTransactionFulfillmentResult>;
export type CycleFulfillmentEnvelope =
	NormalizedEnvelope<GeneratedCycleFulfillmentResult>;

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
export type { ReachedDatePathResult } from "./generated/model/reachedDatePathResult.ts";
export type { FIAnalysisResult } from "./generated/model/fIAnalysisResult.ts";
export type { FIProbabilisticResult } from "./generated/model/fIProbabilisticResult.ts";
export type { FIRow } from "./generated/model/fIRow.ts";
export type { FIRunOutcome } from "./generated/model/fIRunOutcome.ts";
export type { TransactionFulfillmentPathResult } from "./generated/model/transactionFulfillmentPathResult.ts";
export type { CycleFulfillmentPathResult } from "./generated/model/cycleFulfillmentPathResult.ts";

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
export interface ResultSSEData {
	result: StochasticProjectionResult;
}
export interface ErrorSSEData {
	error: string;
}
export type SafeSpendingSettings = Pick<
	GeneratedSafeSpendingSettings,
	"cardAccountIds" | "cashAccountIds" | "billScheduleIds"
> & {
	cardPayoffDay: number;
	/** Null means automatic income; an explicit list (empty means none) is authoritative. */
	incomeScheduleIds: string[] | null;
};

/** Canonical city record stored on a financial profile and returned by city search. */
export type ProfileCity = Omit<
	GeneratedProfileCity,
	"geonameId" | "name" | "region" | "countryCode" | "country"
> & {
	geonameId: number;
	name: string;
	/** GeoNames admin1 display name; may be empty. */
	region: string;
	countryCode: string;
	country: string;
};

/** Per-user financial profile ("About you"), distinct from the identity profile. */
export type FinancialProfile = Omit<
	GeneratedFinancialProfile,
	"city" | "monthlySavingsGoal" | "statedAnnualIncome" | "onboardedAt"
> & {
	city: ProfileCity | null;
	monthlySavingsGoal: number;
	statedAnnualIncome: number | null;
	/** RFC3339 instant onboarding finished or was skipped; null until then. */
	onboardedAt: string | null;
};

/** Read-only income evidence derived by the server; never planned income. */
export type LikelyIncome = Omit<
	GeneratedLikelyIncome,
	"annualEstimate" | "currency" | "merchant" | "cadence"
> & {
	annualEstimate: number;
	currency: string;
	merchant: string;
	cadence: string;
};

export type LikelyIncomeUnavailable = "no-evidence" | "mixed-currencies";

/** GET and PUT response for the financial profile. */
export type FinancialProfileView = Omit<
	GeneratedFinancialProfileView,
	"profile" | "likelyIncome" | "likelyIncomeUnavailable"
> & {
	profile: FinancialProfile;
	likelyIncome: LikelyIncome | null;
	/** Present only when likelyIncome is null. */
	likelyIncomeUnavailable?: LikelyIncomeUnavailable;
};

/** Response for a city prefix search. */
export type CitySearchResult = Omit<GeneratedCitySearchResult, "cities"> & {
	cities: ProfileCity[];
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
		weekdays: recurrence.weekdays ?? undefined,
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

function toGeneratedEvaluationTables(
	tables: EvaluationTables,
): GeneratedEvaluationTables {
	const generated = {} as GeneratedEvaluationTables;
	for (const kind of EVALUATION_KINDS) {
		generated[kind] = tables[kind].map((row) => ({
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
		paymentTerms: model.paymentTerms ?? [],
		plannedPurchases: model.plannedPurchases?.map(toGeneratedPlannedPurchase),
	};
}

function toGeneratedProjectionRuntimeSettings(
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
		cashAccountIds: settings.cashAccountIds,
		billScheduleIds: settings.billScheduleIds,
	};
}

function toGeneratedProfileCity(city: ProfileCity): GeneratedProfileCity {
	return {
		geonameId: city.geonameId,
		name: city.name,
		region: city.region,
		countryCode: city.countryCode,
		country: city.country,
	};
}

/** The PUT body is the full profile object, not wrapped in a view. */
export function toGeneratedFinancialProfile(
	profile: FinancialProfile,
): GeneratedFinancialProfile {
	return {
		city: profile.city ? toGeneratedProfileCity(profile.city) : null,
		monthlySavingsGoal: profile.monthlySavingsGoal,
		statedAnnualIncome: profile.statedAnnualIncome,
		onboardedAt: profile.onboardedAt,
	};
}

function normalizeProfileCity(city: GeneratedProfileCity): ProfileCity {
	return {
		geonameId: city.geonameId,
		name: city.name,
		region: city.region,
		countryCode: city.countryCode,
		country: city.country,
	};
}

function normalizeLikelyIncome(
	income: GeneratedLikelyIncome | null | undefined,
): LikelyIncome | null {
	if (income === null || income === undefined) return null;
	return {
		annualEstimate: income.annualEstimate,
		currency: income.currency,
		merchant: income.merchant,
		cadence: income.cadence,
	};
}

function normalizeLikelyIncomeUnavailable(
	value: string | undefined,
): LikelyIncomeUnavailable | undefined {
	return value === "no-evidence" || value === "mixed-currencies"
		? value
		: undefined;
}

/** A missing profile object is a server contract failure, never a default
 * profile the onboarding could mistake for a new account. */
export function normalizeFinancialProfileView(
	view: GeneratedFinancialProfileView,
): FinancialProfileView {
	if (!isRecord(view) || !isRecord(view.profile))
		throw new Error("The server returned an invalid financial profile.");
	const profile = view.profile;
	return {
		profile: {
			city: profile.city ? normalizeProfileCity(profile.city) : null,
			monthlySavingsGoal: profile.monthlySavingsGoal ?? 0,
			statedAnnualIncome: profile.statedAnnualIncome ?? null,
			onboardedAt: profile.onboardedAt ?? null,
		},
		likelyIncome: normalizeLikelyIncome(view.likelyIncome),
		likelyIncomeUnavailable: normalizeLikelyIncomeUnavailable(
			view.likelyIncomeUnavailable,
		),
	};
}

export function normalizeCitySearchResult(
	result: GeneratedCitySearchResult,
): CitySearchResult {
	if (!isRecord(result))
		throw new Error("The server returned an invalid city search result.");
	return {
		// A null city list means no matches were reported.
		cities: result.cities.map(normalizeProfileCity),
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
		accounts: result.accounts,
		...(result.changeSinceFirstSync
			? {
					changeSinceFirstSync: {
						...result.changeSinceFirstSync,
						fraction: result.changeSinceFirstSync.fraction ?? null,
					},
				}
			: {}),
	};
}

// Saved-model row lists and Safe Spending reads, validated at the same
// boundary as the projection, evaluation-table, profile, city, and
// position normalizers above. A renamed wire field fails here with the
// read's own error instead of surfacing as undefined deep in domain code.

const SAVED_MODEL_ERROR = "The server returned an invalid saved model.";
const SAFE_SPENDING_ERROR =
	"The server returned an invalid Safe Spending summary.";
const SPENDING_REVIEW_ERROR = "The server returned an invalid spending review.";

/** Typed readers over unknown payloads; every mismatch throws the read's
 * boundary error. */
function makeReaders(error: string) {
	const fail = (): never => {
		throw new Error(error);
	};
	const record = (value: unknown): Record<string, unknown> =>
		isRecord(value) ? value : fail();
	const array = (value: unknown): unknown[] =>
		Array.isArray(value) ? value : fail();
	const string = (value: unknown): string =>
		typeof value === "string" ? value : fail();
	const finiteNumber = (value: unknown): number =>
		typeof value === "number" && Number.isFinite(value) ? value : fail();
	const boolean = (value: unknown): boolean =>
		typeof value === "boolean" ? value : fail();
	const nullableString = (value: unknown): string | null =>
		value === null || typeof value === "string" ? value : fail();
	const nullableNumber = (value: unknown): number | null =>
		value === null
			? null
			: typeof value === "number" && Number.isFinite(value)
				? value
				: fail();
	const stringArray = (value: unknown): string[] => {
		const items = array(value);
		for (const item of items) if (typeof item !== "string") fail();
		return [...(items as string[])];
	};
	const nullableStringArray = (value: unknown): string[] | null =>
		value === null ? null : stringArray(value);
	const optionalString = (value: unknown): string | undefined =>
		value === undefined ? undefined : string(value);
	const optionalFiniteNumber = (value: unknown): number | undefined =>
		value === undefined ? undefined : finiteNumber(value);
	const optionalBoolean = (value: unknown): boolean | undefined =>
		value === undefined ? undefined : boolean(value);
	const optionalStringArray = (value: unknown): string[] | undefined =>
		value === undefined ? undefined : stringArray(value);
	const numberArray = (value: unknown): number[] => {
		const items = array(value);
		for (const item of items) finiteNumber(item);
		return [...(items as number[])];
	};
	return {
		record,
		array,
		string,
		finiteNumber,
		boolean,
		nullableString,
		nullableNumber,
		stringArray,
		nullableStringArray,
		optionalString,
		optionalFiniteNumber,
		optionalBoolean,
		optionalStringArray,
		numberArray,
	};
}

type Readers = ReturnType<typeof makeReaders>;

function normalizeAmountResolution(
	rd: Readers,
	value: unknown,
): GeneratedTransactionAmountResolution {
	const amount = rd.record(value);
	const inputs = amount.inputs;
	return {
		resolver: rd.string(amount.resolver),
		config: rd.record(amount.config),
		inputs:
			inputs === undefined || inputs === null
				? {}
				: (rd.record(inputs) as GeneratedTransactionAmountResolution["inputs"]),
	};
}

function normalizeRecurrence(rd: Readers, value: unknown): GeneratedRecurrence {
	const recurrence = rd.record(value);
	return {
		unit: generatedEnum(
			recurrence.unit,
			RecurrenceUnitValues,
			"recurrence unit",
		),
		interval: rd.finiteNumber(recurrence.interval),
		weekdays:
			recurrence.weekdays === undefined
				? undefined
				: rd.numberArray(recurrence.weekdays),
		monthlyMode:
			recurrence.monthlyMode === undefined
				? undefined
				: generatedEnum(
						recurrence.monthlyMode,
						RecurrenceMonthlyModeValues,
						"recurrence monthly mode",
					),
	};
}

function normalizeAccountDisplay(
	rd: Readers,
	value: unknown,
): GeneratedAccountDisplay {
	const display = rd.record(value);
	return {
		name: rd.string(display.name),
		components: rd.array(display.components).map((component) => {
			const entry = rd.record(component);
			return {
				accountId: rd.string(entry.accountId),
				role: rd.string(entry.role),
			};
		}),
		interestScheduleId: rd.string(display.interestScheduleId),
		paymentScheduleId: rd.string(display.paymentScheduleId),
	};
}

function normalizeServedLoanTerms(
	rd: Readers,
	value: unknown,
): GeneratedServedLoanTerms {
	const terms = rd.record(value);
	return {
		annualRate: rd.finiteNumber(terms.annualRate),
		payment: rd.finiteNumber(terms.payment),
		interestFrequency:
			terms.interestFrequency === undefined
				? undefined
				: generatedEnum(
						terms.interestFrequency,
						ServedLoanTermsInterestFrequency,
						"loan interest frequency",
					),
		interestStartDate: rd.string(terms.interestStartDate),
		paymentFrequency:
			terms.paymentFrequency === undefined
				? undefined
				: generatedEnum(
						terms.paymentFrequency,
						ServedLoanTermsPaymentFrequency,
						"loan payment frequency",
					),
		paymentStartDate: rd.string(terms.paymentStartDate),
		fundingAccountId: rd.string(terms.fundingAccountId),
	};
}

function normalizeBalanceRow(
	rd: Readers,
	value: unknown,
): GeneratedAccountBalanceRow {
	const row = rd.record(value);
	return {
		archived: rd.boolean(row.archived),
		availableBalance: rd.optionalFiniteNumber(row.availableBalance),
		balance: rd.finiteNumber(row.balance),
		color: rd.optionalString(row.color),
		componentBalance: rd.optionalFiniteNumber(row.componentBalance),
		currency: rd.optionalString(row.currency),
		display:
			row.display === undefined
				? undefined
				: normalizeAccountDisplay(rd, row.display),
		displayBasis:
			row.displayBasis === undefined
				? undefined
				: generatedEnum(
						row.displayBasis,
						AccountBalanceRowDisplayBasis,
						"account display basis",
					),
		enabled: rd.boolean(row.enabled),
		hasCheckpoint: rd.boolean(row.hasCheckpoint),
		id: rd.string(row.id),
		institution: rd.optionalString(row.institution),
		kind: generatedEnum(row.kind, AccountBalanceRowKind, "account kind"),
		kindSource: rd.nullableString(row.kindSource),
		loanTerms:
			row.loanTerms === undefined
				? undefined
				: normalizeServedLoanTerms(rd, row.loanTerms),
		maxBalance: rd.nullableNumber(row.maxBalance),
		minBalance: rd.nullableNumber(row.minBalance),
		name: rd.string(row.name),
		observedAt: rd.optionalFiniteNumber(row.observedAt),
		observedBalance: rd.optionalFiniteNumber(row.observedBalance),
		observedOn: rd.string(row.observedOn),
		readOnly: rd.boolean(row.readOnly),
		recognizedBusinessKey: rd.optionalString(row.recognizedBusinessKey),
		statementClosingDay: rd.nullableNumber(row.statementClosingDay),
		statementClosingDaySource: rd.nullableString(row.statementClosingDaySource),
		syncOwned: rd.boolean(row.syncOwned),
		syncedName: rd.optionalString(row.syncedName),
	};
}

function normalizeTransactionRow(
	rd: Readers,
	value: unknown,
): GeneratedTransactionRow {
	const row = rd.record(value);
	return {
		amount: normalizeAmountResolution(rd, row.amount),
		annualIncreasePercent: rd.finiteNumber(row.annualIncreasePercent),
		category: optionalGeneratedEnum(
			row.category,
			TransactionRowCategory,
			"transaction category",
		),
		categorySource: rd.optionalString(row.categorySource),
		claim:
			row.claim === undefined
				? undefined
				: (() => {
						const claim = rd.record(row.claim);
						return {
							scheduleId: rd.string(claim.scheduleId),
							occurrenceDate: rd.string(claim.occurrenceDate),
						};
					})(),
		destinations: rd.nullableStringArray(row.destinations),
		enabled: rd.boolean(row.enabled),
		endDate: rd.nullableString(row.endDate),
		fixedAmount: rd.optionalFiniteNumber(row.fixedAmount),
		id: rd.string(row.id),
		name: rd.string(row.name),
		pending: rd.optionalBoolean(row.pending),
		postedTime: rd.optionalFiniteNumber(row.postedTime),
		priority: rd.optionalFiniteNumber(row.priority),
		receiptIds: rd.optionalStringArray(row.receiptIds),
		recognizedBusinessKey: rd.optionalString(row.recognizedBusinessKey),
		sourceAccountId: rd.nullableString(row.sourceAccountId),
		startDate: rd.string(row.startDate),
		syncOwned: rd.boolean(row.syncOwned),
		transactionTime: rd.optionalFiniteNumber(row.transactionTime),
		void: rd.optionalBoolean(row.void),
	};
}

function normalizeScheduleRow(
	rd: Readers,
	value: unknown,
): GeneratedScheduleRow {
	const row = rd.record(value);
	return {
		amount: normalizeAmountResolution(rd, row.amount),
		annualCap: rd.nullableNumber(row.annualCap),
		annualIncreasePercent: rd.finiteNumber(row.annualIncreasePercent),
		destinations: rd.nullableStringArray(row.destinations),
		enabled: rd.boolean(row.enabled),
		endDate: rd.nullableString(row.endDate),
		fixedAmount: rd.optionalFiniteNumber(row.fixedAmount),
		id: rd.string(row.id),
		name: rd.string(row.name),
		priority: rd.finiteNumber(row.priority),
		recurrence: normalizeRecurrence(rd, row.recurrence),
		sourceAccountId: rd.nullableString(row.sourceAccountId),
		startDate: rd.string(row.startDate),
	};
}

function normalizePlannedPurchaseRow(
	rd: Readers,
	value: unknown,
): GeneratedPlannedPurchase {
	const row = rd.record(value);
	return {
		cost: rd.finiteNumber(row.cost),
		earliestDate: rd.string(row.earliestDate),
		enabled: rd.boolean(row.enabled),
		fundingAccountId: rd.optionalString(row.fundingAccountId),
		id: rd.string(row.id),
		name: rd.string(row.name),
		priority: rd.finiteNumber(row.priority),
		setAsidePerPaycheck: rd.nullableNumber(row.setAsidePerPaycheck),
	};
}

function normalizeCheckpointRow(
	rd: Readers,
	value: unknown,
): GeneratedCheckpoint {
	const row = rd.record(value);
	return {
		AccountId: rd.string(row.AccountId),
		Balance: rd.finiteNumber(row.Balance),
		availableBalance: rd.optionalFiniteNumber(row.availableBalance),
		observedAt: rd.finiteNumber(row.observedAt),
		source: rd.optionalString(row.source),
	};
}

function normalizePaymentTermsRow(
	rd: Readers,
	value: unknown,
): GeneratedPaymentTerms {
	const row = rd.record(value);
	return {
		accountId: rd.string(row.accountId),
		dueDay: rd.finiteNumber(row.dueDay),
		minimumFixed: rd.finiteNumber(row.minimumFixed),
		minimumPercent: rd.optionalFiniteNumber(row.minimumPercent),
	};
}

/** The account balances read: every balance row checked before display. */
export function normalizeAccountBalances(
	value: unknown,
): GeneratedAccountBalancesOutputBody {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		accounts: rd
			.array(body.accounts)
			.map((row) => normalizeBalanceRow(rd, row)),
		asOf: rd.string(body.asOf),
		revision: rd.string(body.revision),
	};
}

/** The transaction rows read. */
export function normalizeTransactionList(
	value: unknown,
): GeneratedTransactionListOutputBody {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		transactions: rd
			.array(body.transactions)
			.map((row) => normalizeTransactionRow(rd, row)),
		revision: rd.string(body.revision),
	};
}

/** The schedule rows read. */
export function normalizeScheduleList(
	value: unknown,
): GeneratedScheduleListOutputBody {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		schedules: rd
			.array(body.schedules)
			.map((row) => normalizeScheduleRow(rd, row)),
		revision: rd.string(body.revision),
	};
}

/** The planned-purchase rows read. */
export function normalizePlannedPurchases(
	value: unknown,
): GeneratedListPlannedPurchasesResponse {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		plannedPurchases: rd
			.array(body.plannedPurchases)
			.map((row) => normalizePlannedPurchaseRow(rd, row)),
		revision: rd.string(body.revision),
	};
}

/** The transaction catalog read. */
export function normalizeTransactionCatalog(
	value: unknown,
): GeneratedTransactionCatalogOutputBody {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		items: rd.array(body.items).map((item) => {
			const entry = rd.record(item);
			return {
				id: rd.string(entry.id),
				kind: rd.string(entry.kind),
				name: rd.string(entry.name),
			} satisfies GeneratedCatalogItem;
		}),
		revision: rd.string(body.revision),
	};
}

/** The payment-terms read. */
export function normalizePaymentTermsList(
	value: unknown,
): GeneratedPaymentTermsList {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		paymentTerms: rd
			.array(body.paymentTerms)
			.map((row) => normalizePaymentTermsRow(rd, row)),
		revision: rd.optionalString(body.revision),
	};
}

/** The checkpoint rows read. */
export function normalizeCheckpointList(
	value: unknown,
): GeneratedCheckpointListOutputBody {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	return {
		checkpoints: rd
			.array(body.checkpoints)
			.map((row) => normalizeCheckpointRow(rd, row)),
		revision: rd.string(body.revision),
	};
}

/** The evaluation-summary read: kind tables of row identities and configs.
 * Config payloads are checked as JSON; their per-kind semantics stay with
 * the evaluation config parsers, as in the result-table normalizer. */
export function normalizeEvaluationSummary(
	value: unknown,
): GeneratedEvaluationSummaryOutputBody {
	const rd = makeReaders(SAVED_MODEL_ERROR);
	const body = rd.record(value);
	const tables = rd.record(body.evaluations);
	const evaluations = {} as GeneratedEvaluationTables;
	const out = evaluations as unknown as Record<string, unknown>;
	for (const kind of EVALUATION_KINDS) {
		const table = tables[kind];
		out[kind] =
			table === null || table === undefined
				? []
				: rd.array(table).map((item) => {
						const entry = rd.record(item);
						return {
							instanceId: rd.string(entry.instanceId),
							name: rd.string(entry.name),
							enabled: rd.boolean(entry.enabled),
							config: asJsonValue(entry.config, "evaluation config"),
						};
					});
	}
	return {
		evaluations,
		revision: rd.string(body.revision),
	};
}

function normalizeSpendingByCard(
	rd: Readers,
	value: unknown,
): GeneratedSpendingActivity["byCard"][number] {
	const card = rd.record(value);
	return {
		amount: rd.nullableNumber(card.amount),
		id: rd.string(card.id),
		name: rd.string(card.name),
	};
}

function normalizeSpendingActivityRow(
	rd: Readers,
	value: unknown,
): GeneratedSpendingActivityRow {
	const row = rd.record(value);
	return {
		amount: rd.finiteNumber(row.amount),
		amountKnown: rd.boolean(row.amountKnown),
		category: optionalGeneratedEnum(
			row.category,
			SpendingActivityRowCategory,
			"activity category",
		),
		categorySource: optionalGeneratedEnum(
			row.categorySource,
			SpendingActivityRowCategorySource,
			"activity category source",
		),
		claimOccurrenceDate: rd.optionalString(row.claimOccurrenceDate),
		date: rd.string(row.date),
		destinations: rd.stringArray(row.destinations),
		direction: generatedEnum(
			row.direction,
			SpendingActivityRowDirection,
			"activity direction",
		),
		flow: generatedEnum(row.flow, SpendingActivityRowFlow, "activity flow"),
		merchantKey: rd.optionalString(row.merchantKey),
		name: rd.string(row.name),
		pending: rd.boolean(row.pending),
		scheduleId: rd.optionalString(row.scheduleId),
		sortDate: rd.string(row.sortDate),
		sourceAccountId: rd.nullableString(row.sourceAccountId),
		spendingAmount: rd.finiteNumber(row.spendingAmount),
		spendingAmountUnknown: rd.boolean(row.spendingAmountUnknown),
		transactionId: rd.string(row.transactionId),
	};
}

function normalizeSpendingActivity(
	rd: Readers,
	value: unknown,
): GeneratedSpendingActivity {
	const activity = rd.record(value);
	return {
		byCard: rd
			.array(activity.byCard)
			.map((card) => normalizeSpendingByCard(rd, card)),
		cashPayments: rd
			.array(activity.cashPayments)
			.map((row) => normalizeSpendingActivityRow(rd, row)),
		cashPaymentsTotal: rd.nullableNumber(activity.cashPaymentsTotal),
		count: rd.finiteNumber(activity.count),
		spending: rd
			.array(activity.spending)
			.map((row) => normalizeSpendingActivityRow(rd, row)),
		total: rd.nullableNumber(activity.total),
	};
}

function normalizeSpendingAllocation(
	rd: Readers,
	value: unknown,
): { amount: number; transactionId: string } {
	const allocation = rd.record(value);
	return {
		amount: rd.finiteNumber(allocation.amount),
		transactionId: rd.string(allocation.transactionId),
	};
}

/** The spending-review read behind the Safe Spending activity panels:
 * the server-selected activity rows are checked field by field, and the
 * group, merchant, recurring, and uncategorized tables are checked at
 * their row spines. */
export function normalizeSpendingReview(
	value: unknown,
): GeneratedSpendingReview {
	const rd = makeReaders(SPENDING_REVIEW_ERROR);
	const review = rd.record(value);
	const uncategorized = rd.record(review.uncategorized);
	return {
		activity: normalizeSpendingActivity(rd, review.activity),
		anchoredActivity: rd
			.array(review.anchoredActivity)
			.map((row) => normalizeSpendingActivityRow(rd, row)),
		anchor: rd.string(review.anchor),
		cashAsOf: rd.string(review.cashAsOf),
		count: rd.finiteNumber(review.count),
		groups: rd.array(review.groups).map((item) => {
			const group = rd.record(item);
			return {
				average: rd.nullableNumber(group.average),
				categories: rd.array(group.categories).map((entry) => {
					const category = rd.record(entry);
					return {
						allocations:
							category.allocations === undefined
								? undefined
								: rd
										.array(category.allocations)
										.map((allocation) =>
											normalizeSpendingAllocation(rd, allocation),
										),
						average: rd.nullableNumber(category.average),
						category: generatedEnum(
							category.category,
							SpendingCategoryCategory,
							"spending category",
						),
						count: rd.finiteNumber(category.count),
						total: rd.nullableNumber(category.total),
						transactionIds: rd.stringArray(category.transactionIds),
						typical: rd.nullableNumber(category.typical),
					};
				}),
				count: rd.finiteNumber(group.count),
				group: generatedEnum(group.group, SpendingGroupGroup, "spending group"),
				needsCategoryAllocations:
					group.needsCategoryAllocations === undefined
						? undefined
						: rd
								.array(group.needsCategoryAllocations)
								.map((allocation) =>
									normalizeSpendingAllocation(rd, allocation),
								),
				needsCategoryCount: rd.finiteNumber(group.needsCategoryCount),
				needsCategoryTotal: rd.nullableNumber(group.needsCategoryTotal),
				needsCategoryTransactionIds: rd.stringArray(
					group.needsCategoryTransactionIds,
				),
				total: rd.nullableNumber(group.total),
				transactionIds: rd.stringArray(group.transactionIds),
				typical: rd.nullableNumber(group.typical),
			};
		}),
		merchants: rd.array(review.merchants).map((item) => {
			const merchant = rd.record(item);
			return {
				count: rd.finiteNumber(merchant.count),
				merchantKey: rd.string(merchant.merchantKey),
				name: rd.string(merchant.name),
				total: rd.nullableNumber(merchant.total),
				transactionIds: rd.stringArray(merchant.transactionIds),
			};
		}),
		periodEnd: rd.string(review.periodEnd),
		periodKind: generatedEnum(
			review.periodKind,
			SpendingReviewPeriodKind,
			"spending review period kind",
		),
		periodStart: rd.string(review.periodStart),
		recurring: rd.array(review.recurring).map((item) => {
			const charge = rd.record(item);
			return {
				category: optionalGeneratedEnum(
					charge.category,
					SpendingRecurringChargeCategory,
					"recurring charge category",
				),
				categorySource: optionalGeneratedEnum(
					charge.categorySource,
					SpendingRecurringChargeCategorySource,
					"recurring charge category source",
				),
				date: rd.string(charge.date),
				name: rd.string(charge.name),
				scheduleId: rd.string(charge.scheduleId),
				scheduleName: rd.string(charge.scheduleName),
				spendingAmount: rd.nullableNumber(charge.spendingAmount),
				transactionId: rd.string(charge.transactionId),
			};
		}),
		revision: rd.string(review.revision),
		through: rd.string(review.through),
		total: rd.nullableNumber(review.total),
		uncategorized: {
			allocations:
				uncategorized.allocations === undefined
					? undefined
					: rd
							.array(uncategorized.allocations)
							.map((allocation) => normalizeSpendingAllocation(rd, allocation)),
			average: rd.nullableNumber(uncategorized.average),
			count: rd.finiteNumber(uncategorized.count),
			total: rd.nullableNumber(uncategorized.total),
			transactionIds: rd.stringArray(uncategorized.transactionIds),
			typical: rd.nullableNumber(uncategorized.typical),
		},
	};
}

/** The Safe Spending summary read: period spine, selection lists, cash,
 * paychecks, and planned-purchase summaries checked at the boundary. */
export function normalizeSafeSpendingSummary(
	value: unknown,
): GeneratedSafeSpendingSummary {
	const rd = makeReaders(SAFE_SPENDING_ERROR);
	const summary = rd.record(value);
	const cash = rd.record(summary.cash);
	return {
		candidateBillScheduleIds: rd.stringArray(summary.candidateBillScheduleIds),
		candidateCardAccountIds: rd.stringArray(summary.candidateCardAccountIds),
		candidateCashAccountIds: rd.stringArray(summary.candidateCashAccountIds),
		candidateIncomeScheduleIds: rd.stringArray(
			summary.candidateIncomeScheduleIds,
		),
		cash: {
			available: rd.nullableNumber(cash.available),
			dueBeforeNextPaycheck: rd.nullableNumber(cash.dueBeforeNextPaycheck),
			dueItems: rd.array(cash.dueItems).map((item) => {
				const due = rd.record(item);
				return {
					amount: rd.nullableNumber(due.amount),
					billId: rd.optionalString(due.billId),
					cardAccountId: rd.optionalString(due.cardAccountId),
					date: rd.string(due.date),
					kind: generatedEnum(
						due.kind,
						SafeSpendingDueItemKind,
						"due item kind",
					),
					name: rd.optionalString(due.name),
					purchaseId: rd.optionalString(due.purchaseId),
				};
			}),
			paycheckToday: rd.nullableNumber(cash.paycheckToday),
			spare: rd.nullableNumber(cash.spare),
		},
		cashAsOf: rd.string(summary.cashAsOf),
		effectiveBillScheduleIds: rd.stringArray(summary.effectiveBillScheduleIds),
		effectiveCardAccountIds: rd.stringArray(summary.effectiveCardAccountIds),
		effectiveCashAccountIds: rd.stringArray(summary.effectiveCashAccountIds),
		effectiveIncomeScheduleIds: rd.stringArray(
			summary.effectiveIncomeScheduleIds,
		),
		forecastCashRoom: rd.nullableNumber(summary.forecastCashRoom),
		nextPaycheck: rd.nullableString(summary.nextPaycheck),
		paychecks: rd.array(summary.paychecks).map((item) => {
			const paycheck = rd.record(item);
			return {
				amount: rd.nullableNumber(paycheck.amount),
				bills: rd.array(paycheck.bills).map((bill) => {
					const entry = rd.record(bill);
					return {
						amount: rd.nullableNumber(entry.amount),
						date: rd.string(entry.date),
						id: rd.string(entry.id),
						name: rd.string(entry.name),
						scheduleId: rd.nullableString(entry.scheduleId),
						status: generatedEnum(
							entry.status,
							SafeSpendingBillStatus,
							"paycheck bill status",
						),
						transactionId: rd.nullableString(entry.transactionId),
					};
				}),
				billsPaid: rd.nullableNumber(paycheck.billsPaid),
				billsScheduled: rd.nullableNumber(paycheck.billsScheduled),
				cashLow: rd.nullableNumber(paycheck.cashLow),
				date: rd.string(paycheck.date),
				left: rd.nullableNumber(paycheck.left),
				purchases: rd.array(paycheck.purchases).map((draw) => {
					const entry = rd.record(draw);
					return {
						amount: rd.finiteNumber(entry.amount),
						kind: generatedEnum(
							entry.kind,
							PlannedPurchaseDrawKind,
							"planned purchase draw kind",
						),
						purchaseId: rd.string(entry.purchaseId),
					};
				}),
				purchasesTotal: rd.nullableNumber(paycheck.purchasesTotal),
				received: rd.boolean(paycheck.received),
				savingsGoal: rd.finiteNumber(paycheck.savingsGoal),
				statements: rd.array(paycheck.statements).map((statement) => {
					const entry = rd.record(statement);
					return {
						amount: rd.nullableNumber(entry.amount),
						cardAccountId: rd.string(entry.cardAccountId),
						close: rd.string(entry.close),
						kind: generatedEnum(
							entry.kind,
							SafeSpendingPaycheckStatementKind,
							"paycheck statement kind",
						),
						outstanding: rd.nullableNumber(entry.outstanding),
						start: rd.string(entry.start),
					};
				}),
			};
		}),
		periodStart: rd.string(summary.periodStart),
		plannedPurchases: rd.array(summary.plannedPurchases).map((item) => {
			const purchase = rd.record(item);
			return {
				buyDate: rd.nullableString(purchase.buyDate),
				paycheckDate: rd.nullableString(purchase.paycheckDate),
				purchaseId: rd.string(purchase.purchaseId),
				reason: rd.nullableString(purchase.reason),
				savedByHorizon: rd.nullableNumber(purchase.savedByHorizon),
				status: generatedEnum(
					purchase.status,
					PlannedPurchaseSummaryStatus,
					"planned purchase summary status",
				),
			};
		}),
		reasons: rd.stringArray(summary.reasons),
		shownPaychecks: rd.stringArray(summary.shownPaychecks),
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

function optionalGeneratedEnum<T extends Record<string, string>>(
	value: unknown,
	values: T,
	field: string,
): T[keyof T] | undefined {
	if (value === undefined) return undefined;
	return generatedEnum(value, values, field);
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

function payloadRecord(value: unknown): Record<string, unknown> | null {
	if (value === null) return null;
	if (isRecord(value)) return value;
	throw new Error(ENVELOPE_ERROR);
}

function requiredRecord(value: unknown): Record<string, unknown> {
	if (!isRecord(value)) throw new Error(ENVELOPE_ERROR);
	return value;
}

function requiredString(value: unknown): string {
	if (typeof value !== "string") throw new Error(ENVELOPE_ERROR);
	return value;
}

function requiredNullableString(value: unknown): string | null {
	if (value === null) return null;
	return requiredString(value);
}

function requiredFiniteNumber(value: unknown): number {
	if (typeof value !== "number" || !Number.isFinite(value))
		throw new Error(ENVELOPE_ERROR);
	return value;
}

function requiredNullableNumber(value: unknown): number | null {
	if (value === null) return null;
	return requiredFiniteNumber(value);
}

function requiredBoolean(value: unknown): boolean {
	if (typeof value !== "boolean") throw new Error(ENVELOPE_ERROR);
	return value;
}

/** A schema-required array: present, and either a legacy null (decoded as
 * empty, since arrays are non-nullable on the wire) or built items. */
function nullableArray<Item>(
	value: unknown,
	build: (item: unknown) => Item,
): Item[] {
	if (value === null) return [];
	if (!Array.isArray(value)) throw new Error(ENVELOPE_ERROR);
	return value.map(build);
}

function nullableStringArray(value: unknown): string[] {
	if (value === null) return [];
	if (!Array.isArray(value) || value.some((item) => typeof item !== "string"))
		throw new Error(ENVELOPE_ERROR);
	return [...(value as string[])];
}

/** Optional payload fields (FIRunOutcome): absent stays absent, present is checked. */
function optionalFiniteNumber(value: unknown): number | undefined {
	if (value === undefined) return undefined;
	return requiredFiniteNumber(value);
}

function optionalBoolean(value: unknown): boolean | undefined {
	if (value === undefined) return undefined;
	return requiredBoolean(value);
}

function optionalNullableString(value: unknown): string | null | undefined {
	if (value === undefined) return undefined;
	return requiredNullableString(value);
}

function optionalNullableArray<Item>(
	value: unknown,
	build: (item: unknown) => Item,
): Item[] | undefined {
	if (value === undefined) return undefined;
	return nullableArray(value, build);
}

/** Envelope shell shared by every kind: identity, backend status, payload
 * presence and diagnostics. Each kind builder then copies and validates its
 * payload fields; no builder casts the shell to its envelope type. */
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

function buildReachedDatePath(
	value: Record<string, unknown>,
): GeneratedReachedDatePathResult {
	return {
		alreadyMet: requiredBoolean(value.alreadyMet),
		firstReachedDate: requiredNullableString(value.firstReachedDate),
		reached: requiredBoolean(value.reached),
	};
}

function buildFIMilestones(value: unknown): GeneratedFIMilestones {
	const milestones = requiredRecord(value);
	return {
		firstCoverageDate: requiredNullableString(milestones.firstCoverageDate),
		firstSelfSustainingDate: requiredNullableString(
			milestones.firstSelfSustainingDate,
		),
	};
}

function buildFIAssetContribution(
	value: unknown,
): GeneratedFIAssetContribution {
	const contribution = requiredRecord(value);
	return {
		accountId: requiredString(contribution.accountId),
		annualWithdrawalCapacity: requiredFiniteNumber(
			contribution.annualWithdrawalCapacity,
		),
		balance: requiredFiniteNumber(contribution.balance),
		withdrawalRate: requiredFiniteNumber(contribution.withdrawalRate),
	};
}

function buildFIRow(value: unknown): GeneratedFIRow {
	const row = requiredRecord(value);
	return {
		annualDirectIncome: requiredFiniteNumber(row.annualDirectIncome),
		annualExpenseTarget: requiredFiniteNumber(row.annualExpenseTarget),
		annualWithdrawalCapacity: requiredFiniteNumber(
			row.annualWithdrawalCapacity,
		),
		assetContributions: nullableArray(
			row.assetContributions,
			buildFIAssetContribution,
		),
		coverageRatio: requiredFiniteNumber(row.coverageRatio),
		date: requiredString(row.date),
		isCovered: requiredBoolean(row.isCovered),
		isEligible: requiredBoolean(row.isEligible),
		minimumNetWorth: requiredFiniteNumber(row.minimumNetWorth),
		minimumNetWorthMet: requiredBoolean(row.minimumNetWorthMet),
		netWorth: requiredFiniteNumber(row.netWorth),
		selectedAssetBalance: requiredFiniteNumber(row.selectedAssetBalance),
		totalAnnualCapacity: requiredFiniteNumber(row.totalAnnualCapacity),
	};
}

function buildFIBalanceTrajectoryAccount(
	value: unknown,
): GeneratedFIBalanceTrajectoryAccount {
	const account = requiredRecord(value);
	return {
		accountId: requiredString(account.accountId),
		balance: requiredFiniteNumber(account.balance),
	};
}

function buildFIBalanceTrajectoryPoint(
	value: unknown,
): GeneratedFIBalanceTrajectoryPoint {
	const point = requiredRecord(value);
	return {
		accounts: nullableArray(point.accounts, buildFIBalanceTrajectoryAccount),
		date: requiredString(point.date),
	};
}

function buildFIFirstShortfall(value: unknown): GeneratedFIFirstShortfall {
	const shortfall = requiredRecord(value);
	return {
		constraints: nullableStringArray(shortfall.constraints),
		date: requiredString(shortfall.date),
		realizedAmount: requiredFiniteNumber(shortfall.realizedAmount),
		relatedAccountIds: nullableStringArray(shortfall.relatedAccountIds),
		requestedAmount: requiredFiniteNumber(shortfall.requestedAmount),
		shortfallAmount: requiredFiniteNumber(shortfall.shortfallAmount),
	};
}

function buildFIWithdrawalSummary(
	value: unknown,
): GeneratedFIWithdrawalSummary {
	const withdrawals = requiredRecord(value);
	return {
		firstShortfall:
			withdrawals.firstShortfall === null
				? null
				: buildFIFirstShortfall(withdrawals.firstShortfall),
		firstShortfallDate: requiredNullableString(withdrawals.firstShortfallDate),
		realizedAmount: requiredFiniteNumber(withdrawals.realizedAmount),
		requestedAmount: requiredFiniteNumber(withdrawals.requestedAmount),
		shortfallAmount: requiredFiniteNumber(withdrawals.shortfallAmount),
	};
}

function buildFIRunOutcome(value: unknown): GeneratedFIRunOutcome {
	const outcome = requiredRecord(value);
	return {
		balanceTrajectory: optionalNullableArray(
			outcome.balanceTrajectory,
			buildFIBalanceTrajectoryPoint,
		),
		candidateDate: requiredString(outcome.candidateDate),
		cycleEstablished: requiredBoolean(outcome.cycleEstablished),
		endingRealSelectedAssetBalance: optionalFiniteNumber(
			outcome.endingRealSelectedAssetBalance,
		),
		endingSelectedAssetBalance: optionalFiniteNumber(
			outcome.endingSelectedAssetBalance,
		),
		expensesFullyCovered: optionalBoolean(outcome.expensesFullyCovered),
		firstShortfallDate: optionalNullableString(outcome.firstShortfallDate),
		hadWithdrawalShortfall: optionalBoolean(outcome.hadWithdrawalShortfall),
		initialCoverageMet: requiredBoolean(outcome.initialCoverageMet),
		minimumNetWorthMet: requiredBoolean(outcome.minimumNetWorthMet),
		principalReplenished: optionalBoolean(outcome.principalReplenished),
		simulationAttempted: optionalBoolean(outcome.simulationAttempted),
		startingRealSelectedAssetBalance: optionalFiniteNumber(
			outcome.startingRealSelectedAssetBalance,
		),
		startingSelectedAssetBalance: optionalFiniteNumber(
			outcome.startingSelectedAssetBalance,
		),
		status: requiredString(outcome.status),
		withdrawals:
			outcome.withdrawals === undefined
				? undefined
				: buildFIWithdrawalSummary(outcome.withdrawals),
	};
}

function buildFIAnalysisResult(
	value: Record<string, unknown>,
): GeneratedFIAnalysisResult {
	return {
		milestones: buildFIMilestones(value.milestones),
		rows: nullableArray(value.rows, buildFIRow),
		runOutcomes: nullableArray(value.runOutcomes, buildFIRunOutcome),
	};
}

function buildFIProbabilisticResult(
	value: Record<string, unknown>,
): GeneratedFIProbabilisticResult {
	return {
		fiCycleSuccessProbability: requiredFiniteNumber(
			value.fiCycleSuccessProbability,
		),
		selfSustainingDate: requiredNullableString(value.selfSustainingDate),
		selfSustainingProbability: requiredNullableNumber(
			value.selfSustainingProbability,
		),
	};
}

function buildTransactionFulfillmentPath(
	value: Record<string, unknown>,
): GeneratedTransactionFulfillmentPathResult {
	return {
		completionRate: requiredFiniteNumber(value.completionRate),
		destinationLimitedAmount: requiredFiniteNumber(
			value.destinationLimitedAmount,
		),
		firstUnderfulfilledDate: requiredNullableString(
			value.firstUnderfulfilledDate,
		),
		realizedAmount: requiredFiniteNumber(value.realizedAmount),
		requestedAmount: requiredFiniteNumber(value.requestedAmount),
		unfulfilledAmount: requiredFiniteNumber(value.unfulfilledAmount),
	};
}

function buildCycleFulfillmentPath(
	value: Record<string, unknown>,
): GeneratedCycleFulfillmentPathResult {
	return {
		accountIds: nullableStringArray(value.accountIds),
		budget: requiredFiniteNumber(value.budget),
		cycleEnd: requiredString(value.cycleEnd),
		cycleStart: requiredString(value.cycleStart),
		daysLeft: requiredFiniteNumber(value.daysLeft),
		daysTotal: requiredFiniteNumber(value.daysTotal),
		recordedSpend: requiredFiniteNumber(value.recordedSpend),
		remaining: requiredFiniteNumber(value.remaining),
		scheduledSpend: requiredFiniteNumber(value.scheduledSpend),
		shortfall: requiredFiniteNumber(value.shortfall),
		spent: requiredFiniteNumber(value.spent),
		statementDay: requiredFiniteNumber(value.statementDay),
		windowStart: requiredString(value.windowStart),
		withinBudget: requiredBoolean(value.withinBudget),
	};
}

/**
 * One runtime boundary normalizer per kind, shared by deterministic JSON and
 * the SSE stream. Each builder copies the fields the UI consumes and
 * validates nested element shapes against the generated schema, in the style
 * of `normalizeDiagnostic`, instead of casting the unchecked shell.
 */
export function normalizeFinancialIndependenceEnvelope(
	value: unknown,
): FinancialIndependenceEnvelope {
	const shell = envelopeShell(value);
	return {
		instanceId: shell.instanceId,
		status: shell.status,
		deterministic: shell.deterministic
			? buildFIAnalysisResult(shell.deterministic)
			: null,
		probabilistic: shell.probabilistic
			? buildFIProbabilisticResult(shell.probabilistic)
			: null,
		diagnostics: shell.diagnostics,
	};
}

function reachedDateEnvelope(value: unknown) {
	const shell = envelopeShell(value);
	return {
		instanceId: shell.instanceId,
		status: shell.status,
		deterministic: shell.deterministic
			? buildReachedDatePath(shell.deterministic)
			: null,
		probabilistic: null,
		diagnostics: shell.diagnostics,
	};
}

function normalizeNetWorthThresholdEnvelope(
	value: unknown,
): NetWorthThresholdEnvelope {
	return reachedDateEnvelope(value);
}

function normalizeAccountBalanceEnvelope(
	value: unknown,
): AccountBalanceEnvelope {
	return reachedDateEnvelope(value);
}

function normalizeTransactionFulfillmentEnvelope(
	value: unknown,
): TransactionFulfillmentEnvelope {
	const shell = envelopeShell(value);
	return {
		instanceId: shell.instanceId,
		status: shell.status,
		deterministic: shell.deterministic
			? buildTransactionFulfillmentPath(shell.deterministic)
			: null,
		probabilistic: null,
		diagnostics: shell.diagnostics,
	};
}

function normalizeCycleFulfillmentEnvelope(
	value: unknown,
): CycleFulfillmentEnvelope {
	const shell = envelopeShell(value);
	return {
		instanceId: shell.instanceId,
		status: shell.status,
		deterministic: shell.deterministic
			? buildCycleFulfillmentPath(shell.deterministic)
			: null,
		probabilistic: null,
		diagnostics: shell.diagnostics,
	};
}

const ENVELOPE_BUILDERS: {
	[K in EvaluationKind]: (value: unknown) => EvaluationResultEnvelope;
} = {
	financialIndependence: normalizeFinancialIndependenceEnvelope,
	netWorthThreshold: normalizeNetWorthThresholdEnvelope,
	accountBalance: normalizeAccountBalanceEnvelope,
	transactionFulfillment: normalizeTransactionFulfillmentEnvelope,
	cycleFulfillment: normalizeCycleFulfillmentEnvelope,
};

function requiredEnvelopes(
	table: Record<string, unknown>,
	key: string,
	build: (value: unknown) => EvaluationResultEnvelope,
): EvaluationResultEnvelope[] {
	if (!Object.hasOwn(table, key))
		throw new Error(
			"The server returned an incomplete evaluation result table.",
		);
	const value = table[key];
	if (value === null) return [];
	if (!Array.isArray(value))
		throw new Error("The server returned an invalid evaluation result table.");
	return value.map(build);
}

/**
 * Normalize the five known result tables. Unknown or future kinds are
 * dropped, not folded into the typed tables object: every consumer loops
 * over EVALUATION_KINDS (outcome renderers, cards), so a dropped kind is
 * invisible exactly as a folded one was, without the returned type
 * asserting kinds it does not describe. Known kinds normalize identically
 * to the previous shell-cast behavior on valid payloads.
 */
export function normalizeEvaluationResultTables(
	value: unknown,
): EvaluationResultTables {
	if (!isRecord(value))
		throw new Error("The server returned no evaluation result tables.");
	const tables: EvaluationResultTables = {
		financialIndependence: [],
		netWorthThreshold: [],
		accountBalance: [],
		transactionFulfillment: [],
		cycleFulfillment: [],
	};
	const out = tables as unknown as Record<string, EvaluationResultEnvelope[]>;
	for (const kind of EVALUATION_KINDS) {
		const build = ENVELOPE_BUILDERS[kind];
		if (!build) continue;
		out[kind] = requiredEnvelopes(value, kind, build);
	}
	return tables;
}

const PROJECTION_ERROR = "The server returned an invalid projection result.";

function projectionRecord(value: unknown): Record<string, unknown> {
	if (!isRecord(value)) throw new Error(PROJECTION_ERROR);
	return value;
}

function projectionString(value: unknown): string {
	if (typeof value !== "string") throw new Error(PROJECTION_ERROR);
	return value;
}

function projectionNullableString(value: unknown): string | null {
	if (value === null) return null;
	return projectionString(value);
}

function projectionNetWorthChange(
	value: unknown,
):
	| import("./generated/model/netWorthChangeSinceFirstSync.ts").NetWorthChangeSinceFirstSync
	| undefined {
	if (value === undefined || value === null) return undefined;
	const record = requiredRecord(value);
	return {
		amount: projectionFiniteNumber(record.amount),
		baselineNetWorth: projectionFiniteNumber(record.baselineNetWorth),
		date: projectionString(record.date),
		...(record.fraction === undefined
			? {}
			: { fraction: projectionFiniteNumber(record.fraction) }),
	};
}

function projectionFiniteNumber(value: unknown): number {
	if (typeof value !== "number" || !Number.isFinite(value))
		throw new Error(PROJECTION_ERROR);
	return value;
}

function projectionBoolean(value: unknown): boolean {
	if (typeof value !== "boolean") throw new Error(PROJECTION_ERROR);
	return value;
}

function buildFundingGapEntry(value: unknown): FundingGapLedgerEntry {
	const entry = projectionRecord(value);
	return {
		amount: projectionFiniteNumber(entry.amount),
		counterpartAccountName:
			entry.counterpartAccountName === undefined
				? undefined
				: projectionString(entry.counterpartAccountName),
		date: projectionString(entry.date),
		flow: projectionString(entry.flow),
		iconKind: generatedEnum(
			entry.iconKind,
			FundingGapLedgerEntryIconKindValues,
			"funding gap icon kind",
		),
		id: projectionString(entry.id),
		name: projectionString(entry.name),
		transactionId: projectionString(entry.transactionId),
	};
}

function buildFundingGapEvidence(
	value: unknown,
): FundingGapEvidence | undefined {
	if (value === undefined || value === null) return undefined;
	const evidence = projectionRecord(value);
	if (
		evidence.entries !== null &&
		evidence.entries !== undefined &&
		!Array.isArray(evidence.entries)
	)
		throw new Error(PROJECTION_ERROR);
	return {
		availableAmount: projectionFiniteNumber(evidence.availableAmount),
		entries: (evidence.entries ?? []).map(buildFundingGapEntry),
		fundingAccountId: projectionString(evidence.fundingAccountId),
		fundingAccountName: projectionString(evidence.fundingAccountName),
		openingBalance: projectionFiniteNumber(evidence.openingBalance),
		requiredAmount: projectionFiniteNumber(evidence.requiredAmount),
		unfulfilledAmount: projectionFiniteNumber(evidence.unfulfilledAmount),
		windowStartDate: projectionString(evidence.windowStartDate),
	};
}

function normalizeTransactionEvent(value: unknown): TransactionEvent {
	const event = projectionRecord(value);
	if (event.accountDeltas !== null && !Array.isArray(event.accountDeltas))
		throw new Error(PROJECTION_ERROR);
	if (
		event.bindingConstraints !== undefined &&
		event.bindingConstraints !== null &&
		!Array.isArray(event.bindingConstraints)
	)
		throw new Error(PROJECTION_ERROR);
	const origin = projectionRecord(event.origin);
	const availableAmount =
		event.availableAmount === undefined
			? undefined
			: projectionFiniteNumber(event.availableAmount);
	let fulfillment: TransactionFulfillment | undefined;
	if (event.fulfillment !== undefined) {
		const record = projectionRecord(event.fulfillment);
		fulfillment = {
			unfulfilledAmount: projectionFiniteNumber(record.unfulfilledAmount),
		};
	}
	return {
		date: projectionString(event.date),
		sequence: projectionFiniteNumber(event.sequence),
		origin: { transactionId: projectionString(origin.transactionId) },
		requestedAmount: projectionFiniteNumber(event.requestedAmount),
		realizedAmount: projectionFiniteNumber(event.realizedAmount),
		accountDeltas:
			event.accountDeltas === null
				? []
				: (event.accountDeltas as unknown[]).map((delta) => {
						const record = projectionRecord(delta);
						return {
							accountId: projectionString(record.accountId),
							delta: projectionFiniteNumber(record.delta),
						};
					}),
		bindingConstraints:
			event.bindingConstraints === undefined ||
			event.bindingConstraints === null
				? undefined
				: (event.bindingConstraints as unknown[]).map((constraint, index) =>
						asJsonValue(constraint, `bindingConstraints[${index}]`),
					),
		availableAmount,
		fulfillment,
		fundingGap: buildFundingGapEvidence(event.fundingGap),
	};
}

/**
 * Build the client projection result field by field from unchecked JSON.
 * The fetch mutator casts parsed JSON to the generated result type, so this
 * normalizer is the boundary that actually checks it, mirroring the SSE
 * path: totals, milestones, summary, timeline rows, account summaries, and
 * transaction events are each validated before domain code reads them.
 * Valid golden payloads normalize identically to the previous typed copy.
 */
export function normalizeProjectionResult(value: unknown): ProjectionResult {
	const result = projectionRecord(value);
	const timeline = projectionRecord(result.timeline);
	if (
		timeline.rows !== null &&
		timeline.rows !== undefined &&
		!Array.isArray(timeline.rows)
	)
		throw new Error(PROJECTION_ERROR);
	const totals = projectionRecord(result.totals);
	const milestones = projectionRecord(result.milestones);
	const summary = projectionRecord(result.summary);
	const changeSinceFirstSync = projectionNetWorthChange(
		summary.changeSinceFirstSync,
	);
	if (
		result.accountSummaries !== null &&
		result.accountSummaries !== undefined &&
		!Array.isArray(result.accountSummaries)
	)
		throw new Error(PROJECTION_ERROR);
	if (
		result.transactionEvents !== undefined &&
		result.transactionEvents !== null &&
		!Array.isArray(result.transactionEvents)
	)
		throw new Error(PROJECTION_ERROR);
	return {
		timeline: {
			rows: (timeline.rows ?? []).map((rowValue) => {
				const row = projectionRecord(rowValue);
				if (
					row.accountSnapshots !== null &&
					row.accountSnapshots !== undefined &&
					!Array.isArray(row.accountSnapshots)
				)
					throw new Error(PROJECTION_ERROR);
				return {
					date: projectionString(row.date),
					isHistorical: projectionBoolean(row.isHistorical),
					netWorth: projectionFiniteNumber(row.netWorth),
					accountSnapshots: (row.accountSnapshots ?? []).map(
						(snapshotValue) => {
							const snapshot = projectionRecord(snapshotValue);
							return {
								accountId: projectionString(snapshot.accountId),
								balance: projectionFiniteNumber(snapshot.balance),
							};
						},
					),
					externalInflowAmount: projectionFiniteNumber(
						row.externalInflowAmount,
					),
					externalOutflowAmount: projectionFiniteNumber(
						row.externalOutflowAmount,
					),
					internalTransferAmount: projectionFiniteNumber(
						row.internalTransferAmount,
					),
				};
			}),
		},
		accountSummaries: (result.accountSummaries ?? []).map((summaryValue) => {
			const account = projectionRecord(summaryValue);
			return {
				accountId: projectionString(account.accountId),
				color: projectionNullableString(account.color),
				enabled: projectionBoolean(account.enabled),
				endingBalance: projectionFiniteNumber(account.endingBalance),
				name: projectionString(account.name),
				startingBalance: projectionFiniteNumber(account.startingBalance),
			};
		}),
		totals: {
			externalInflowAmount: projectionFiniteNumber(totals.externalInflowAmount),
			externalOutflowAmount: projectionFiniteNumber(
				totals.externalOutflowAmount,
			),
			internalTransferAmount: projectionFiniteNumber(
				totals.internalTransferAmount,
			),
		},
		milestones: {
			latestHistoricalDate: projectionNullableString(
				milestones.latestHistoricalDate,
			),
			projectionStartDate: projectionString(milestones.projectionStartDate),
		},
		summary: {
			currentNetWorth: projectionFiniteNumber(summary.currentNetWorth),
			finalNetWorth: projectionFiniteNumber(summary.finalNetWorth),
			...(changeSinceFirstSync ? { changeSinceFirstSync } : {}),
		},
		evaluations: normalizeEvaluationResultTables(result.evaluations),
		transactionEvents:
			result.transactionEvents === undefined ||
			result.transactionEvents === null
				? undefined
				: (result.transactionEvents as unknown[]).map(
						normalizeTransactionEvent,
					),
	};
}
