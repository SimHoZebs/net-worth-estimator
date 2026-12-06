import { describe, expect, it, vi } from "vitest";
import {
	isFinancialModel,
	MAX_IMPORT_BYTES,
	ModelImportError,
	parseFinancialModel,
	readImportFile,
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
			parseFinancialModel({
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
		expect(isFinancialModel(value)).toBe(false);
		const result = parseFinancialModel({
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
		expect(isFinancialModel(missing)).toBe(true);
		const nulled = {
			...model,
			evaluations: {
				...model.evaluations,
				accountBalance: null,
				cycleFulfillment: null,
			},
		};
		expect(isFinancialModel(nulled)).toBe(true);
		expect(isFinancialModel({ ...model, evaluations: {} })).toBe(true);
	});
	it("accepts empty tables for subsequent authoritative server validation", () => {
		expect(
			isFinancialModel({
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
			parseFinancialModel({
				text: JSON.stringify(input),
				malformedMessage: "Invalid model JSON",
			}),
		).toEqual(input);
	});
	it.each([
		"The selected model file is not valid JSON.",
		"The selected server model file is not valid JSON.",
	])("retains caller-specific malformed JSON copy", (malformedMessage) => {
		const result = parseFinancialModel({ text: "{", malformedMessage });
		expect(result).toBeInstanceOf(ModelImportError);
		expect(result).toHaveProperty("message", malformedMessage);
		expect(result).toHaveProperty("cause", expect.any(SyntaxError));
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
