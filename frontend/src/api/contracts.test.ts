import { describe, expect, expectTypeOf, it } from "vitest";
import {
	NO_CEILING_SENTINEL,
	NO_FLOOR_SENTINEL,
	type AmountPreset,
	type BackendAccount,
	type BackendPlannedPurchase,
	type BackendSchedule,
	type BackendTransaction,
	type DeterministicProjectionRequest,
	type EvaluationResultEnvelope,
	type EvaluationTables,
	type FinancialModel,
	type FinancialModelResponse,
	normalizeEvaluationResultTables,
	type ProjectionResult,
	type ProjectionRuntimeSettings,
	type SafeSpendingSettings,
	type ServerStatus,
} from "./contracts.ts";
import type {
	Account as GeneratedAccount,
	AmountPreset as GeneratedAmountPreset,
	EvaluationResultTablesFinancialIndependenceItem,
	EvaluationTables as GeneratedEvaluationTables,
	FinancialModel as GeneratedFinancialModel,
	FinancialModelResponse as GeneratedFinancialModelResponse,
	PlannedPurchase as GeneratedPlannedPurchase,
	ProjectionRequestBody,
	ProjectionResult as GeneratedProjectionResult,
	ProjectionRuntimeSettings as GeneratedProjectionRuntimeSettings,
	SafeSpendingSettings as GeneratedSafeSpendingSettings,
	Schedule as GeneratedSchedule,
	StatusOutputBody,
	Transaction as GeneratedTransaction,
} from "./generated/model/index.ts";

describe("backend API contracts", () => {
	it("exposes finite account-bound sentinels for wire compatibility", () => {
		expect(NO_FLOOR_SENTINEL).toBe(-10_000_000_000_000);
		expect(NO_CEILING_SENTINEL).toBe(10_000_000_000_000);
	});

	it("normalizes evaluation envelopes from unknown server payloads", () => {
		const tables = normalizeEvaluationResultTables({
			financialIndependence: null,
			netWorthThreshold: [
				{
					instanceId: "target",
					status: "satisfied",
					deterministic: { reached: true, firstReachedDate: "2026-02-01" },
					probabilistic: null,
					diagnostics: [
						{
							code: "source",
							severity: "warning",
							message: "Missing source",
							relatedAccountIds: null,
							relatedTransactionIds: ["tx"],
						},
					],
				},
			],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: null,
		});
		expect(tables).toEqual({
			financialIndependence: [],
			netWorthThreshold: [
				{
					instanceId: "target",
					status: "satisfied",
					deterministic: { reached: true, firstReachedDate: "2026-02-01" },
					probabilistic: null,
					diagnostics: [
						{
							code: "source",
							severity: "warning",
							message: "Missing source",
							relatedAccountIds: undefined,
							relatedTransactionIds: ["tx"],
						},
					],
				},
			],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		});
		expect(() =>
			normalizeEvaluationResultTables({
				financialIndependence: [],
				netWorthThreshold: [
					{ instanceId: "missing-payload", name: "Missing", status: "warning" },
				],
				accountBalance: [],
				transactionFulfillment: [],
			}),
		).toThrow("invalid evaluation result envelope");
	});
});

/** The client view may narrow values, but it must never drop or rename a
 * generated key: a snapshot change then fails this test at compile time. */
describe("generated payload key parity", () => {
	it("keeps the same keys as the generated model", () => {
		expectTypeOf<keyof FinancialModel>().toEqualTypeOf<
			keyof GeneratedFinancialModel
		>();
		expectTypeOf<keyof BackendAccount>().toEqualTypeOf<
			keyof GeneratedAccount
		>();
		expectTypeOf<keyof BackendTransaction>().toEqualTypeOf<
			keyof GeneratedTransaction
		>();
		expectTypeOf<keyof BackendSchedule>().toEqualTypeOf<
			keyof GeneratedSchedule
		>();
		expectTypeOf<keyof BackendPlannedPurchase>().toEqualTypeOf<
			keyof GeneratedPlannedPurchase
		>();
		expectTypeOf<keyof EvaluationTables>().toEqualTypeOf<
			keyof GeneratedEvaluationTables
		>();
		expectTypeOf<keyof EvaluationResultEnvelope>().toEqualTypeOf<
			keyof EvaluationResultTablesFinancialIndependenceItem
		>();
		expectTypeOf<keyof ProjectionResult>().toEqualTypeOf<
			keyof GeneratedProjectionResult
		>();
		expectTypeOf<keyof ProjectionRuntimeSettings>().toEqualTypeOf<
			keyof GeneratedProjectionRuntimeSettings
		>();
		expectTypeOf<keyof AmountPreset>().toEqualTypeOf<
			keyof GeneratedAmountPreset
		>();
		expectTypeOf<keyof SafeSpendingSettings>().toEqualTypeOf<
			keyof GeneratedSafeSpendingSettings
		>();
		expectTypeOf<keyof ServerStatus>().toEqualTypeOf<keyof StatusOutputBody>();
		expectTypeOf<keyof FinancialModelResponse>().toEqualTypeOf<
			keyof GeneratedFinancialModelResponse
		>();
		expectTypeOf<keyof DeterministicProjectionRequest>().toEqualTypeOf<
			Exclude<keyof ProjectionRequestBody, "model" | "overrides">
		>();
	});
});
