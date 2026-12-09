import { isRecord } from "../domain/guards.ts";
import { EVALUATION_KINDS } from "./contracts.ts";
import type { FinancialModel } from "./index.ts";

export class ModelImportError extends Error {
	readonly detail: string;

	constructor({ detail, cause }: { detail: string; cause?: unknown }) {
		super(detail, { cause });
		this.name = "ModelImportError";
		this.detail = detail;
	}
}

export const MAX_IMPORT_BYTES = 2_000_000;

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
export function isFinancialModel(value: unknown): value is FinancialModel {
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

export function parseFinancialModel({
	text,
	malformedMessage,
}: {
	text: string;
	malformedMessage: string;
}): FinancialModel | ModelImportError {
	try {
		const value: unknown = JSON.parse(text);
		if (!isFinancialModel(value))
			return new ModelImportError({
				detail:
					"Choose a Waypoint server model JSON file with accounts, checkpoints, transactions, and evaluations.",
			});
		return value;
	} catch (cause) {
		return new ModelImportError({ detail: malformedMessage, cause });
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
