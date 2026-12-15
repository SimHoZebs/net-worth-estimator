import { expect, it } from "vitest";
import * as endpoints from "./generated/endpoints.ts";

// The network-transport boundary (only the Orval mutators reach fetch
// and friends) is enforced by oxlint's no-restricted-globals rule in
// frontend/.oxlintrc.json. This file keeps the coverage contract: every
// operation in the committed OpenAPI snapshot has a generated client
// function in generated/endpoints.ts, with no hand-described exceptions.

function operationFunctionName(operationId: string): string {
	return operationId.replace(/-([a-z0-9])/g, (_match, letter: string) =>
		letter.toUpperCase(),
	);
}

it("covers every OpenAPI operation with a generated client function", () => {
	const sources = import.meta.glob<string>("../../openapi.snapshot.json", {
		query: "?raw",
		import: "default",
		eager: true,
	});
	const raw = Object.values(sources)[0];
	if (!raw) throw new Error("frontend/openapi.snapshot.json is missing");
	const snapshot = JSON.parse(raw) as {
		paths: Record<string, Record<string, { operationId?: string }>>;
	};
	const failures: string[] = [];
	for (const [path, methods] of Object.entries(snapshot.paths)) {
		for (const [method, operation] of Object.entries(methods)) {
			const operationId = operation.operationId;
			if (!operationId) {
				failures.push(`${method} ${path}: missing operationId`);
				continue;
			}
			const name = operationFunctionName(operationId);
			const candidate = (endpoints as Record<string, unknown>)[name];
			if (typeof candidate !== "function")
				failures.push(
					`${method} ${path}: no generated client function ${name}`,
				);
		}
	}
	expect(failures).toEqual([]);
});
