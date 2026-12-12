import { beforeEach, expect, it } from "vitest";
import { acceptTestResource } from "./resource.ts";
import { stubTestServer } from "./waypointServer.ts";

beforeEach(() => acceptTestResource());

// Operations the shared fake deliberately does not serve, keyed by operation
// (method + path) so field changes never trip this gate. Each entry names
// the dedicated mock, transport, or per-test stub that covers the route
// instead. A backend route addition lands here as a failure: either teach
// the fake the route or record why it stays out.
const SERVED_ELSEWHERE: Record<string, string> = {
	// Identity flows stub fetch per test in auth/*.
	"delete /v1/auth/sessions": "per-test stubs in auth/*",
	"get /v1/auth/profile": "per-test stubs in auth/*",
	"get /v1/auth/session": "per-test stubs in auth/*",
	"get /v1/auth/sessions": "per-test stubs in auth/*",
	"patch /v1/auth/profile": "per-test stubs in auth/*",
	"post /v1/auth/change-password": "per-test stubs in auth/*",
	"post /v1/auth/logout": "per-test stubs in auth/*",
	// The device authorization flow has no fetch callers yet; see the
	// hand-described operations in api/clientBoundary.test.ts.
	"post /v1/auth/device/poll": "device flow without fetch callers yet",
	"post /v1/auth/device/refresh": "device flow without fetch callers yet",
	"post /v1/auth/device/start": "device flow without fetch callers yet",
	// Deterministic and streaming projections run through the dedicated
	// remoteProjection mock, not the shared fake.
	"post /v1/projections/deterministic": "mocks/remoteProjection.ts",
	"post /v1/projections/stochastic": "mocks/remoteProjection.ts",
	// Safe spending has its own mock plus per-test stubs.
	"get /v1/safe-spending-settings":
		"mocks/safeSpendingSummary.ts and per-test stubs",
	"get /v1/safe-spending-summary":
		"mocks/safeSpendingSummary.ts and per-test stubs",
	"post /v1/safe-spending-summary/preview":
		"mocks/safeSpendingSummary.ts and per-test stubs",
	"put /v1/safe-spending-settings":
		"mocks/safeSpendingSummary.ts and per-test stubs",
	"get /v1/spending-review": "mocks/spendingReview.ts and per-test stubs",
	// Business logos are same-origin image URLs, never fetch clients.
	"get /v1/assets/business-logos/{key}":
		"same-origin image URLs (lib/businessLogos.ts)",
	"get /v1/assets/business-logos/{key}/{version}":
		"same-origin image URLs (lib/businessLogos.ts)",
	// Receipt pixels travel over the binary transport; the upload flow has
	// per-test stubs. The remaining receipt JSON routes await coverage.
	"get /v1/receipts/{id}/image":
		"binary transport (api/waypoint-fetch.test.ts)",
	"put /v1/receipts/{id}/image":
		"binary transport (api/waypoint-fetch.test.ts)",
	"post /v1/receipts": "multipart upload flow (api/waypoint-fetch.test.ts)",
	// The provider callback is a top-level browser navigation, not fetch.
	"get /v1/integrations/gmail/callback": "browser navigation, never fetch",
	// Analysis findings keep per-test stubs in their own area.
	"get /v1/analysis-findings":
		"per-test stubs (state/cardKindSuggestion.test.tsx)",
	"patch /v1/analysis-findings/{id}":
		"per-test stubs (state/cardKindSuggestion.test.tsx)",
	// Resolver discovery keeps its caching stub in its own area.
	"get /v1/amount-resolvers":
		"per-test stubs (state/workspaceResources.test.ts)",
	// Pinned evaluations keep per-test stubs in their own area.
	"get /v1/pinned-evaluations":
		"per-test stubs (state/pinnedEvaluations.test.ts)",
	"put /v1/pinned-evaluations":
		"per-test stubs (state/pinnedEvaluations.test.ts)",
	// Position resolution keeps per-test stubs in its own area.
	"post /v1/position": "per-test stubs (state/useCurrentPosition.test.tsx)",
	// The routes below have callers but no fetch test yet. Extend the fake
	// when those areas migrate their stubs here.
	"delete /v1/integrations/gmail/credential": "no fetch test yet",
	"delete /v1/receipts/{id}": "no fetch test yet",
	"delete /v1/sync/simplefin/credential": "no fetch test yet",
	"delete /v1/transfer-links/by-leg/{transactionId}": "no fetch test yet",
	"get /v1/analyses": "no fetch test yet",
	"get /v1/analysis-findings/{id}/pattern-to-existing-schedule-preview":
		"no fetch test yet",
	"get /v1/analysis-findings/{id}/pattern-to-new-schedule-preview":
		"no fetch test yet",
	"get /v1/card-statements": "no fetch test yet",
	"get /v1/integrations": "no fetch test yet",
	"get /v1/integrations/gmail/auth-url": "no fetch test yet",
	"get /v1/integrations/gmail/credential": "no fetch test yet",
	"get /v1/integrations/gmail/receipts": "no fetch test yet",
	"get /v1/receipts/{id}": "no fetch test yet",
	"get /v1/schedules/{id}/occurrences": "no fetch test yet",
	"get /v1/sync/simplefin/accounts": "no fetch test yet",
	"get /v1/sync/simplefin/credential": "no fetch test yet",
	"get /v1/transactions/{id}/receipts": "no fetch test yet",
	"get /v1/transactions/{id}/statement-payment-suggestions":
		"no fetch test yet",
	"get /v1/transfer-links": "no fetch test yet",
	"patch /v1/integrations/gmail/receipts/{id}": "no fetch test yet",
	"patch /v1/receipts/{id}": "no fetch test yet",
	"patch /v1/statement-allocations/{id}": "no fetch test yet",
	"post /v1/analysis-findings/{id}/feedback": "no fetch test yet",
	"post /v1/analysis-findings/{id}/pattern-to-existing-schedule":
		"no fetch test yet",
	"post /v1/analysis-findings/{id}/pattern-to-new-schedule":
		"no fetch test yet",
	"post /v1/analysis-findings/{id}/transfer-pair": "no fetch test yet",
	"post /v1/card-statements/{id}/allocations": "no fetch test yet",
	"post /v1/flows": "no fetch test yet",
	"post /v1/integrations/gmail/scan": "no fetch test yet",
	"post /v1/loans": "no fetch test yet",
	"post /v1/receipts/{id}/extract": "no fetch test yet",
	"post /v1/sync/simplefin": "no fetch test yet",
	"post /v1/sync/simplefin/accounts/{bridgeAccountId}/supersede":
		"no fetch test yet",
	"post /v1/sync/simplefin/credential": "no fetch test yet",
	"put /v1/integrations/gmail/lookback": "no fetch test yet",
	"put /v1/loans/{id}": "no fetch test yet",
};

it("handles every OpenAPI operation in the shared fetch fake", async () => {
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
	const documented = new Set<string>();
	for (const [path, methods] of Object.entries(snapshot.paths))
		for (const method of Object.keys(methods))
			documented.add(`${method} ${path}`);
	const stale = Object.keys(SERVED_ELSEWHERE).filter(
		(key) => !documented.has(key),
	);
	expect(stale).toEqual([]);

	const server = stubTestServer();
	const missing: string[] = [];
	for (const key of [...documented].sort()) {
		if (key in SERVED_ELSEWHERE) continue;
		const [method, ...rest] = key.split(" ");
		const concrete = rest.join(" ").replaceAll(/\{[^}]+\}/g, "test");
		try {
			await server.fetcher(concrete, {
				method: method!.toUpperCase(),
				headers: { "Content-Type": "application/json" },
				body: ["post", "put", "patch", "delete"].includes(method!)
					? "{}"
					: undefined,
			});
		} catch (cause) {
			if (
				cause instanceof Error &&
				cause.message.startsWith("Unexpected test API call")
			)
				missing.push(key);
		}
	}
	expect(missing).toEqual([]);
});

it("serves the account classification notice routes end to end", async () => {
	const server = stubTestServer();

	const list = await (
		await server.fetcher("/v1/account-classification-notices", {
			method: "GET",
		})
	).json();
	expect(list).toEqual({ batches: [] });

	const dismissed = await (
		await server.fetcher("/v1/account-classification-notices/class-1/dismiss", {
			method: "POST",
		})
	).json();
	expect(dismissed.classification.id).toBe("class-1");
	expect(dismissed.classification.outcome).toBe("active");
	expect(dismissed.classification.dismissedAt).not.toBeNull();

	const reverted = await (
		await server.fetcher("/v1/account-classification-notices/class-1/revert", {
			method: "POST",
		})
	).json();
	expect(reverted.classification.outcome).toBe("reverted");
	expect(reverted.classification.outcomeKind).toBe("cash");

	const batch = await (
		await server.fetcher(
			"/v1/account-classification-notices/batch/batch-1/dismiss",
			{ method: "POST" },
		)
	).json();
	expect(batch).toEqual({ syncBatchId: "batch-1", dismissed: [] });
});
