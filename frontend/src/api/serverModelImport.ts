import {
	type FinancialModel,
	toGeneratedFinancialModel,
} from "@/api/contracts.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { responseScopeError } from "@/api/scopedRequest.ts";
import { importModel } from "@/api/generated/endpoints.ts";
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
	preconditions: {
		hasWorkspace: boolean;
		readOnly: boolean;
		loading: boolean;
	};
	recover: (model: FinancialModel) => Promise<boolean>;
	reload: () => Promise<void>;
};

// The server owns the import diff: authored fields come from the document,
// stored lifecycle state stays in place, and row order follows the document.
// The client sends one document and reloads authoritative state. The
// document arrives as a checked preview; the full model is constructed
// explicitly here, at the import point, and authoritative state replaces it
// through the reload after a successful import.
export async function importServerModel({
	model,
	preconditions,
	recover,
	reload,
}: ServerModelImportOptions & {
	model: FinancialModelPreview;
}): Promise<boolean | Error> {
	const scope = getUserScope();
	const build = () => {
		const built = toFinancialModel(model);
		if (built instanceof ModelImportError)
			return new ServerModelImportError({
				detail: built.message,
				cause: built,
			});
		return built;
	};
	if (!preconditions.hasWorkspace) {
		const built = build();
		if (built instanceof Error) return built;
		return recover(built);
	}
	if (preconditions.readOnly)
		return new ServerModelImportError({
			detail: READ_ONLY_IMPORT_MESSAGE,
		});
	if (preconditions.loading)
		return new ServerModelImportError({
			detail:
				"Wait for the current server operation to finish before importing a model.",
		});
	const built = build();
	if (built instanceof Error) return built;
	let applied: Awaited<ReturnType<typeof importModel>>;
	try {
		applied = await importModel({ model: toGeneratedFinancialModel(built) });
	} catch (cause) {
		return cause instanceof Error ? cause : new Error(String(cause));
	}
	const changed = responseScopeError(scope);
	if (changed) return changed;
	if (!applied.data.saved) {
		const details = (applied.data.issues ?? [])
			.filter((issue) => issue.severity === "error")
			.map((issue) => issue.message)
			.filter(Boolean)
			.join(" ");
		return new ServerModelImportError({
			detail: `The server rejected this model${details ? `: ${details}` : "."}`,
		});
	}
	await reload();
	return responseScopeError(scope) ?? true;
}
