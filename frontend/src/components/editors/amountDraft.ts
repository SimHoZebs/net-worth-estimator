import type { TransactionAmountResolution } from "../../api/contracts.ts";
import {
	amountRecipe,
	readPath,
	writePath,
} from "../../domain/amountCatalog.ts";

/** All editable paths for a recipe, derived from its field descriptors. */
function pathsFor(id: string): Record<string, string[]> {
	return Object.fromEntries(
		(amountRecipe(id)?.fields ?? []).map((field) => [field.key, field.path]),
	);
}

export function templateFieldsFromAmount(
	id: string,
	amount: TransactionAmountResolution | undefined,
): Record<string, string> {
	if (!amount) return {};
	return Object.fromEntries(
		Object.entries(pathsFor(id)).flatMap(([field, path]) => {
			const value = readPath(amount, path);
			return value === undefined
				? []
				: [
						[
							field,
							typeof value === "object" ? JSON.stringify(value) : String(value),
						],
					];
		}),
	);
}

/** Change only the paths the user edited. Preserve the saved resolver and all other inputs. */
export function patchTemplateAmount(
	id: string,
	source: TransactionAmountResolution,
	built: TransactionAmountResolution,
	fields: Record<string, string>,
): TransactionAmountResolution {
	const next = structuredClone(source);
	const paths = pathsFor(id);
	for (const field of Object.keys(fields)) {
		const path = paths[field];
		if (!path) continue;
		writePath(next, path, readPath(built, path));
	}
	const normalize = amountRecipe(id)?.normalizeProvider;
	if (normalize && readPath(next, normalize.path) !== undefined) {
		writePath(next, [...normalize.path, "source"], "provider");
		writePath(next, [...normalize.path, "provider"], normalize.provider);
	}
	return next;
}
