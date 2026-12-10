import { describe, expect, it, vi } from "vitest";
import {
	isFinancialModelPreview,
	MAX_IMPORT_BYTES,
	ModelImportError,
	parseFinancialModelPreview,
	readImportFile,
	toFinancialModel,
} from "./modelImport.ts";

const model = {
	sourcePath: "models/household",
	accounts: [{ id: "cash", name: "Cash", enabled: true }],
	checkpoints: [{ AccountId: "cash", Balance: 100, observedAt: 1769903999 }],
	transactions: [{ id: "pay", name: "Pay", enabled: true }],
	schedules: [{ id: "salary", name: "Salary", enabled: true }],
	evaluations: {
		financialIndependence: [],
		netWorthThreshold: [],
		accountBalance: [],
		transactionFulfillment: [],
		cycleFulfillment: [],
	},
};

describe("server model import parsing", () => {
	it("preserves the complete financial model and additional server fields", () => {
		const input = { ...model, additionalServerField: { value: 42 } };
		expect(
			parseFinancialModelPreview({
				text: JSON.stringify(input),
				malformedMessage: "Invalid model JSON",
			}),
		).toEqual(input);
	});
	it.each([
		null,
		[],
		"model",
		{ accounts: [] },
		{ ...model, sourcePath: null },
		{ ...model, accounts: [null] },
		{ ...model, accounts: [{ id: "cash", name: "Cash" }] },
		{
			...model,
			checkpoints: [
				{ AccountId: "cash", Balance: "100", observedAt: 1769903999 },
			],
		},
		{ ...model, transactions: [{ id: "pay", name: 1, enabled: true }] },
		{
			...model,
			schedules: [{ id: "salary", name: 1, enabled: true }],
		},
	])("rejects an unsafe preview envelope: %j", (value) => {
		expect(isFinancialModelPreview(value)).toBe(false);
		const result = parseFinancialModelPreview({
			text: JSON.stringify(value),
			malformedMessage: "Invalid model JSON",
		});
		expect(result).toBeInstanceOf(ModelImportError);
	});
	it("accepts missing or null evaluation tables as empty", () => {
		const missing = {
			...model,
			evaluations: {
				financialIndependence: [],
				netWorthThreshold: [],
				transactionFulfillment: [],
			},
		};
		expect(isFinancialModelPreview(missing)).toBe(true);
		const nulled = {
			...model,
			evaluations: {
				...model.evaluations,
				accountBalance: null,
				cycleFulfillment: null,
			},
		};
		expect(isFinancialModelPreview(nulled)).toBe(true);
		expect(isFinancialModelPreview({ ...model, evaluations: {} })).toBe(true);
		// Parsing constructs the preview explicitly: missing and null
		// tables become empty lists the preview counts can read.
		const parsed = parseFinancialModelPreview({
			text: JSON.stringify(missing),
			malformedMessage: "Invalid model JSON",
		});
		expect(parsed).not.toBeInstanceOf(ModelImportError);
		if (parsed instanceof ModelImportError) throw parsed;
		expect(parsed.evaluations.accountBalance).toEqual([]);
		expect(parsed.evaluations.cycleFulfillment).toEqual([]);
	});
	it("accepts empty tables for subsequent authoritative server validation", () => {
		expect(
			isFinancialModelPreview({
				...model,
				accounts: [],
				checkpoints: [],
				transactions: [],
				schedules: [],
			}),
		).toBe(true);
	});
	it("leaves references and evaluation row validation to the server", () => {
		const input = {
			...model,
			checkpoints: [
				{ AccountId: "missing", Balance: 100, observedAt: 1769903999 },
			],
			evaluations: {
				...model.evaluations,
				netWorthThreshold: [{ id: "review-on-server" }],
			},
		};
		expect(
			parseFinancialModelPreview({
				text: JSON.stringify(input),
				malformedMessage: "Invalid model JSON",
			}),
		).toEqual(input);
	});
	it.each([
		"The selected model file is not valid JSON.",
		"The selected server model file is not valid JSON.",
	])("retains caller-specific malformed JSON copy", (malformedMessage) => {
		const result = parseFinancialModelPreview({ text: "{", malformedMessage });
		expect(result).toBeInstanceOf(ModelImportError);
		expect(result).toHaveProperty("message", malformedMessage);
		expect(result).toHaveProperty("cause", expect.any(SyntaxError));
	});
});

describe("full model construction from a preview", () => {
	const previewModel = {
		sourcePath: "models/household",
		accounts: [
			{
				id: "cash",
				name: "Cash",
				enabled: true,
				kind: "cash",
				color: "blue",
			},
		],
		checkpoints: [{ AccountId: "cash", Balance: 100, observedAt: 1769903999 }],
		transactions: [
			{
				id: "pay",
				name: "Pay",
				enabled: true,
				amount: {
					resolver: "literal",
					config: { value: 10 },
					inputs: {},
				},
				destinations: ["cash"],
				sourceAccountId: null,
				postedTime: 1769903999,
				transactionTime: 1769903999,
			},
		],
		evaluations: {},
	};

	it("constructs a complete model with server defaults for absent fields", () => {
		const built = toFinancialModel(previewModel);
		expect(built).not.toBeInstanceOf(ModelImportError);
		if (built instanceof ModelImportError) throw built;
		expect(built.accounts[0]).toMatchObject({
			id: "cash",
			kind: "cash",
			color: "blue",
			minBalance: null,
			maxBalance: null,
			statementClosingDay: null,
			statementClosingDaySource: null,
		});
		expect(built.schedules).toEqual([]);
		expect(built.evaluations).toEqual({
			financialIndependence: [],
			netWorthThreshold: [],
			accountBalance: [],
			transactionFulfillment: [],
			cycleFulfillment: [],
		});
		expect(built.transactions[0]?.amount).toEqual({
			resolver: "literal",
			config: { value: 10 },
			inputs: {},
		});
	});

	it("rejects account rows missing kind at construction, not as a complete model", () => {
		const missingKind = {
			...previewModel,
			accounts: [{ id: "cash", name: "Cash", enabled: true }],
		};
		// The preview envelope still passes: it never claimed the kind.
		expect(isFinancialModelPreview(missingKind)).toBe(true);
		const built = toFinancialModel(missingKind);
		expect(built).toBeInstanceOf(ModelImportError);
		expect((built as ModelImportError).message).toContain("kind");
	});

	it("rejects transaction rows missing an amount at construction", () => {
		const built = toFinancialModel({
			...previewModel,
			transactions: [{ id: "pay", name: "Pay", enabled: true }],
		});
		expect(built).toBeInstanceOf(ModelImportError);
	});

	it("rejects a present unknown displayBasis at construction, mentioning the basis", () => {
		const built = toFinancialModel({
			...previewModel,
			accounts: [
				{
					id: "cash",
					name: "Cash",
					enabled: true,
					kind: "cash",
					color: "blue",
					displayBasis: "ledger",
				},
			],
		});
		expect(built).toBeInstanceOf(ModelImportError);
		expect((built as ModelImportError).message).toContain("basis");
	});

	it("preserves a valid displayBasis from the file", () => {
		const built = toFinancialModel({
			...previewModel,
			accounts: [
				{
					id: "cash",
					name: "Cash",
					enabled: true,
					kind: "cash",
					color: "blue",
					displayBasis: "posted",
				},
			],
		});
		expect(built).not.toBeInstanceOf(ModelImportError);
		if (built instanceof ModelImportError) throw built;
		expect(built.accounts[0]?.displayBasis).toBe("posted");
	});

	it("rejects amount bindings carrying fields from the other variant", () => {
		const withInputs = (inputs: Record<string, unknown>) =>
			toFinancialModel({
				...previewModel,
				transactions: [
					{
						id: "pay",
						name: "Pay",
						enabled: true,
						amount: { resolver: "expression", config: {}, inputs },
						destinations: ["cash"],
						sourceAccountId: null,
						postedTime: 1769903999,
						transactionTime: 1769903999,
					},
				],
			});
		expect(
			withInputs({
				amount: {
					source: "literal",
					value: 1,
					provider: "account-balance",
				},
			}),
		).toBeInstanceOf(ModelImportError);
		expect(
			withInputs({
				amount: {
					source: "provider",
					provider: "account-balance",
					arguments: {},
					value: 1,
				},
			}),
		).toBeInstanceOf(ModelImportError);
	});

	it("preserves valid literal and provider amount bindings from the file", () => {
		const withInputs = (inputs: Record<string, unknown>) =>
			toFinancialModel({
				...previewModel,
				transactions: [
					{
						id: "pay",
						name: "Pay",
						enabled: true,
						amount: { resolver: "expression", config: {}, inputs },
						destinations: ["cash"],
						sourceAccountId: null,
						postedTime: 1769903999,
						transactionTime: 1769903999,
					},
				],
			});
		const literal = withInputs({ amount: { source: "literal", value: 42.5 } });
		expect(literal).not.toBeInstanceOf(ModelImportError);
		if (literal instanceof ModelImportError) throw literal;
		expect(literal.transactions[0]?.amount.inputs).toEqual({
			amount: { source: "literal", value: 42.5 },
		});
		const provider = withInputs({
			amount: {
				source: "provider",
				provider: "account-balance",
				arguments: {},
			},
		});
		expect(provider).not.toBeInstanceOf(ModelImportError);
		if (provider instanceof ModelImportError) throw provider;
		expect(provider.transactions[0]?.amount.inputs).toEqual({
			amount: {
				source: "provider",
				provider: "account-balance",
				arguments: {},
			},
		});
	});

	it("rejects a schedule recurrence without an interval at construction", () => {
		const built = toFinancialModel({
			...previewModel,
			schedules: [
				{
					id: "salary",
					name: "Salary",
					enabled: true,
					amount: {
						resolver: "literal",
						config: { value: 10 },
						inputs: {},
					},
					recurrence: { unit: "week", weekdays: [1] },
					destinations: ["cash"],
					sourceAccountId: null,
					startDate: "2026-02-01",
				},
			],
		});
		expect(built).toBeInstanceOf(ModelImportError);
		expect((built as ModelImportError).message).toContain("interval");
	});

	it("preserves a schedule recurrence interval from the file", () => {
		const built = toFinancialModel({
			...previewModel,
			schedules: [
				{
					id: "salary",
					name: "Salary",
					enabled: true,
					amount: {
						resolver: "literal",
						config: { value: 10 },
						inputs: {},
					},
					recurrence: { unit: "week", interval: 2, weekdays: [1] },
					destinations: ["cash"],
					sourceAccountId: null,
					startDate: "2026-02-01",
				},
			],
		});
		expect(built).not.toBeInstanceOf(ModelImportError);
		if (built instanceof ModelImportError) throw built;
		expect(built.schedules[0]?.recurrence.interval).toBe(2);
	});
});

describe("import file reading", () => {
	it("rejects oversized files before reading them", async () => {
		const text = vi.fn().mockResolvedValue("{}");
		const result = await readImportFile({
			file: { size: MAX_IMPORT_BYTES + 1, text },
			oversizedMessage: "Choose a smaller model.",
		});
		expect(result).toBeInstanceOf(ModelImportError);
		expect(text).not.toHaveBeenCalled();
	});
	it("allows a file exactly at the size limit", async () => {
		const text = vi.fn().mockResolvedValue("model text");
		expect(
			await readImportFile({
				file: { size: MAX_IMPORT_BYTES, text },
				oversizedMessage: "Too large",
			}),
		).toBe("model text");
		expect(text).toHaveBeenCalledOnce();
	});
	it("distinguishes an unreadable file from malformed JSON and preserves its cause", async () => {
		const cause = new Error("Read failed");
		const result = await readImportFile({
			file: { size: 10, text: () => Promise.reject(cause) },
			oversizedMessage: "Too large",
		});
		expect(result).toBeInstanceOf(ModelImportError);
		expect(result).toHaveProperty("cause", cause);
	});
});
