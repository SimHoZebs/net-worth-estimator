import type { FinancialModel } from "@/api/contracts.ts";
import {
	type FinancialModelPreview,
	ModelImportError,
	toFinancialModel,
} from "@/api/modelImport.ts";

export const READ_ONLY_IMPORT_MESSAGE =
	"The server is read-only. The selected model was not uploaded.";

export class ServerModelImportError extends Error {
	readonly detail: string;

	constructor({ detail, cause }: { detail: string; cause?: unknown }) {
		super(detail, { cause });
		this.name = "ServerModelImportError";
		this.detail = detail;
	}
}

export type ServerModelImportOptions = {
	recover: (model: FinancialModel) => Promise<boolean>;
};

// Recovery import: the server holds no model, so the checked preview is
// constructed into a full model here, at the import point, and handed to
// the recovery activation. Nothing is uploaded until activation runs.
export async function importServerModel({
	model,
	recover,
}: ServerModelImportOptions & {
	model: FinancialModelPreview;
}): Promise<boolean | Error> {
	const built = toFinancialModel(model);
	if (built instanceof ModelImportError)
		return new ServerModelImportError({
			detail: built.message,
			cause: built,
		});
	return recover(built);
}
