import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import { ok } from "../mocks/fetch.ts";
import {
	recordedRequests,
	setupQueryScope,
	teardownQueryScope,
	ServerQueryWrapper,
} from "../mocks/testScope.tsx";
import { useAnalysisFindingsFeed } from "./analysisFindingsFeed.ts";
import { useCardKindSuggestion } from "./cardKindSuggestion.ts";

function finding(overrides: Partial<AnalysisFinding> = {}): AnalysisFinding {
	return {
		analysisType: "card-kind",
		analyzerVersion: "v1",
		dismissed: false,
		evidence: [
			{
				code: "debt-balance",
				reason: "The balance behaves like a debt.",
				transactionIds: null,
			},
		],
		feedbackRevision: 0,
		firstDetectedAt: 1,
		id: "card-1",
		inputRevision: 1,
		kind: "credit_card",
		lastCheckedAt: 2,
		product: "",
		provider: "",
		role: "",
		runId: "run-1",
		stale: false,
		status: "active",
		strength: "strong",
		transactionId: "",
		accountId: "account-1",
		...overrides,
	} as AnalysisFinding;
}

function requestParam(url: string, name: string): string | null {
	return new URL(url, "http://localhost").searchParams.get(name);
}

function getRequests(fetcher: ReturnType<typeof vi.fn>) {
	return recordedRequests(fetcher).filter(
		(request) => request.method === "GET",
	);
}

beforeEach(() => setupQueryScope());
afterEach(() => teardownQueryScope());

it("requests findings with the viewed account filter", async () => {
	const fetcher = vi.fn(async (url: unknown) =>
		ok({
			findings:
				requestParam(String(url), "accountIds") === "account-1"
					? [finding(), { ...finding(), id: "other", accountId: "account-2" }]
					: [],
			nextCursor: "",
		}),
	);
	vi.stubGlobal("fetch", fetcher);
	const hook = renderHook(() => useCardKindSuggestion("account-1", "cash"), {
		wrapper: ServerQueryWrapper,
	});
	await waitFor(() => expect(hook.result.current.finding?.id).toBe("card-1"));
	expect(hook.result.current.finding?.kind).toBe("credit_card");
	expect(getRequests(fetcher).length).toBeGreaterThan(0);
	expect(
		getRequests(fetcher).every(
			(request) => requestParam(request.url, "accountIds") === "account-1",
		),
	).toBe(true);
	expect(
		recordedRequests(fetcher).filter((request) => request.method === "PATCH"),
	).toEqual([]);
});

it("issues no findings request when the account already declares a card kind", async () => {
	const fetcher = vi.fn(async () =>
		ok({ findings: [finding()], nextCursor: "" }),
	);
	vi.stubGlobal("fetch", fetcher);
	const hook = renderHook(
		() => useCardKindSuggestion("account-1", "credit_card"),
		{ wrapper: ServerQueryWrapper },
	);
	await waitFor(() => expect(hook.result.current.loading).toBe(false));
	expect(hook.result.current.finding).toBeUndefined();
	expect(fetcher).not.toHaveBeenCalled();
});

it("walks later pages when the account's finding is not on the first page", async () => {
	const fetcher = vi.fn(async (url: unknown) => {
		const page = requestParam(String(url), "cursor") || "0";
		return ok({
			findings: page === "1" ? [finding()] : [],
			nextCursor: page === "0" ? "1" : "",
		});
	});
	vi.stubGlobal("fetch", fetcher);
	const hook = renderHook(() => useCardKindSuggestion("account-1", "cash"), {
		wrapper: ServerQueryWrapper,
	});
	await waitFor(() => expect(hook.result.current.finding?.id).toBe("card-1"));
	expect(
		getRequests(fetcher).map((request) => requestParam(request.url, "cursor")),
	).toEqual(["", "1"]);
});

it("scopes the refetch to the newly viewed account after a switch", async () => {
	const fetcher = vi.fn(async (url: unknown) =>
		ok({
			findings:
				requestParam(String(url), "accountIds") === "account-2"
					? [finding({ id: "card-2", accountId: "account-2" })]
					: [],
			nextCursor: "",
		}),
	);
	vi.stubGlobal("fetch", fetcher);
	const hook = renderHook(
		({ accountId }) => useCardKindSuggestion(accountId, "cash"),
		{
			initialProps: { accountId: "account-1" },
			wrapper: ServerQueryWrapper,
		},
	);
	await waitFor(() => expect(hook.result.current.loading).toBe(false));
	expect(hook.result.current.finding).toBeUndefined();
	hook.rerender({ accountId: "account-2" });
	await waitFor(() => expect(hook.result.current.finding?.id).toBe("card-2"));
	expect(
		getRequests(fetcher).some(
			(request) => requestParam(request.url, "accountIds") === "account-2",
		),
	).toBe(true);
});

it("dismisses through the existing finding endpoint and drops the card", async () => {
	let dismissed = false;
	let dismissBody: unknown;
	const fetcher = vi.fn(async (url: unknown, init?: RequestInit) => {
		const path = String(url);
		if (init?.method === "PATCH" && path === "/v1/analysis-findings/card-1") {
			dismissBody = JSON.parse(String(init.body ?? "{}"));
			dismissed = true;
			return ok({});
		}
		return ok({ findings: dismissed ? [] : [finding()], nextCursor: "" });
	});
	vi.stubGlobal("fetch", fetcher);
	const hook = renderHook(() => useCardKindSuggestion("account-1", "cash"), {
		wrapper: ServerQueryWrapper,
	});
	await waitFor(() => expect(hook.result.current.finding?.id).toBe("card-1"));
	await act(async () => {
		expect(await hook.result.current.dismiss()).toBe(true);
	});
	await waitFor(() => expect(hook.result.current.finding).toBeUndefined());
	expect(
		recordedRequests(fetcher).some(
			(request) =>
				request.url === "/v1/analysis-findings/card-1" &&
				request.method === "PATCH",
		),
	).toBe(true);
	expect(dismissBody).toEqual({ dismissed: true });
});

it("refreshes the complete findings feed after a dismissal", async () => {
	let dismissed = false;
	const fetcher = vi.fn(async (url: unknown, init?: RequestInit) => {
		const path = String(url);
		if (init?.method === "PATCH" && path === "/v1/analysis-findings/card-1") {
			dismissed = true;
			return ok({});
		}
		const scoped = requestParam(path, "accountIds") === "account-1";
		return ok({
			findings:
				scoped && !dismissed
					? [finding()]
					: [finding({ id: "pattern-1", kind: "recurring" })],
			nextCursor: "",
		});
	});
	vi.stubGlobal("fetch", fetcher);
	const hook = renderHook(
		() => ({
			suggestion: useCardKindSuggestion("account-1", "cash"),
			complete: useAnalysisFindingsFeed(),
		}),
		{ wrapper: ServerQueryWrapper },
	);
	await waitFor(() =>
		expect(hook.result.current.suggestion.finding?.id).toBe("card-1"),
	);
	await waitFor(() =>
		expect(hook.result.current.complete.data?.length).toBeGreaterThan(0),
	);
	const before = getRequests(fetcher).length;
	await act(async () => {
		expect(await hook.result.current.suggestion.dismiss()).toBe(true);
	});
	await waitFor(() =>
		expect(
			getRequests(fetcher)
				.slice(before)
				.map((request) => requestParam(request.url, "accountIds")),
		).toEqual(expect.arrayContaining(["account-1", null])),
	);
});
