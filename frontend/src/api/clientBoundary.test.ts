import { expect, it } from "vitest";
import { routes } from "./generated/endpoints.ts";

// The network-transport boundary (only the Orval mutator reaches fetch
// and friends) is enforced by oxlint's no-restricted-globals rule in
// frontend/.oxlintrc.json; this file keeps the route-table contract.

it("keeps every route-table operation in the OpenAPI contract", () => {
	const sources = import.meta.glob<string>("../../openapi.snapshot.json", {
		query: "?raw",
		import: "default",
		eager: true,
	});
	const raw = Object.values(sources)[0];
	if (!raw) throw new Error("frontend/openapi.snapshot.json is missing");
	const snapshot = JSON.parse(raw) as {
		paths: Record<string, Record<string, unknown>>;
	};
	// Unused operations and routes served by the handwritten Groups, Inbox, or
	// sharing clients stay in OpenAPI without a generated route-table entry.
	const handDescribed = new Set([
		"get /v1/assets/business-logos/{key}",
		"get /v1/assets/business-logos/{key}/{version}",
		"get /v1/financial-model",
		"get /v1/integrations/gmail/callback",
		"get /v1/groups",
		"post /v1/groups",
		"get /v1/groups/{groupId}",
		"patch /v1/groups/{groupId}",
		"delete /v1/groups/{groupId}",
		"post /v1/groups/{groupId}/leave",
		"get /v1/groups/{groupId}/invites",
		"post /v1/groups/{groupId}/invites",
		"delete /v1/groups/{groupId}/invites/{inviteId}",
		"get /v1/groups/{groupId}/members",
		"patch /v1/groups/{groupId}/members/{accountId}",
		"delete /v1/groups/{groupId}/members/{accountId}",
		"post /v1/invites/accept",
		"get /v1/shared/policies/{groupId}",
		"put /v1/shared/policies/{groupId}",
		"post /v1/shared/policies/{groupId}/preview",
		"get /v1/shared/grants",
		"post /v1/shared/grants",
		"delete /v1/shared/grants",
		"post /v1/shared/exclusions",
		"delete /v1/shared/exclusions",
		"get /v1/shared/transactions",
		"get /v1/shared/transactions/{ownerKind}/{ownerHash}/{transactionId}",
		"post /v1/shared/copies",
		"get /v1/shared/groups/{groupId}/feed",
		"post /v1/groups/{groupId}/card-total-shares",
		"get /v1/groups/{groupId}/card-total-shares",
		"delete /v1/groups/{groupId}/card-total-shares/{shareId}",
		"get /v1/shared/card-totals",
		"get /v1/inbox",
		"post /v1/inbox/shares/accept",
		"post /v1/inbox/shares/decline",
		"post /v1/auth/device/start",
		"post /v1/auth/device/poll",
		"post /v1/auth/device/refresh",
	]);
	const documented = new Set<string>();
	const failures: string[] = [];
	for (const [operation, route] of Object.entries(routes)) {
		const method = route.method.toLowerCase();
		const key = `${method} ${route.path}`;
		if (
			!(route.path in snapshot.paths) ||
			!(method in snapshot.paths[route.path]!)
		)
			failures.push(`${operation}: ${key}`);
		documented.add(key);
	}
	for (const [path, methods] of Object.entries(snapshot.paths)) {
		for (const method of Object.keys(methods)) {
			const key = `${method} ${path}`;
			if (!documented.has(key) && !handDescribed.has(key))
				failures.push(`contract only: ${key}`);
		}
	}
	expect(failures).toEqual([]);
});
