import { createMemoryHistory } from "@tanstack/react-router";
import { describe, expect, it } from "vitest";
import { normalizeBasepath, stripBasepath } from "./navigation.ts";
import { createWorkspaceRouter } from "./router.ts";

async function load(entry: string, options?: { basepath?: string }) {
	const router = createWorkspaceRouter(
		createMemoryHistory({ initialEntries: [entry] }),
		options,
	);
	await router.load();
	return router;
}

async function loadApp(entry: string) {
	return load(entry, { basepath: "/app" });
}

describe("workspace router", () => {
	it.each(["401", "0", "true", "false", "null"])(
		"preserves the account ID %s in the nested detail route",
		async (name) => {
			const router = await load(`/accounts/${encodeURIComponent(name)}`);
			const match = router.state.matches[router.state.matches.length - 1]!;
			expect(match.routeId).toBe("/accounts/$accountId");
			expect(match.params).toMatchObject({ accountId: name });
			expect(
				router.state.matches.find((item) => item.staticData.page)?.staticData
					.page,
			).toBe("accounts");
			const link = router.buildLocation({
				to: "/accounts/$accountId",
				params: { accountId: name },
			});
			const reloaded = await load(link.href);
			const reloadedMatch =
				reloaded.state.matches[reloaded.state.matches.length - 1]!;
			expect(reloadedMatch.routeId).toBe("/accounts/$accountId");
			expect(reloadedMatch.params).toMatchObject({ accountId: name });
		},
	);
	it("matches group parameters through the nested route", async () => {
		const router = await load("/groups/household%20one");
		const match = router.state.matches[router.state.matches.length - 1]!;
		expect(match.routeId).toBe("/groups/$groupId");
		expect(match.params).toMatchObject({ groupId: "household one" });
		expect(
			router.state.matches.find((item) => item.staticData.page)?.staticData
				.page,
		).toBe("groups");
	});

	it("canonicalizes root while preserving validated search", async () => {
		const router = await load("/?evidence=position&gmail=connected");
		expect(router.state.location.pathname).toBe("/outlook");
		expect(router.state.location.search).toMatchObject({
			evidence: "position",
			gmail: "connected",
		});
	});

	it("retains malformed overlay links for an explicit error", async () => {
		const router = await load(
			"/accounts?editor=account&id=a&id=b&gmail=connected",
		);
		expect(router.state.location.search).toEqual({
			editor: "account",
			id: ["a", "b"],
			gmail: "connected",
		});
	});

	it("removes unrelated search without discarding a valid overlay", async () => {
		const router = await load(
			"/accounts?editor=account&id=new&unrelated=value",
		);
		expect(router.state.location.search).toEqual({
			editor: "account",
			id: "new",
		});
	});

	it("ordinary page navigation clears editor return context", async () => {
		const router = await load("/accounts");
		await router.navigate({
			to: "/accounts",
			search: { editor: "account", id: "new", returnEvidence: "position" },
		});
		expect(router.state.location.search.gmail).toBeUndefined();
		await router.navigate({ to: "/transactions" });
		expect(router.state.location.search.gmail).toBeUndefined();
		expect(router.state.location.search.returnEvidence).toBeUndefined();
	});
});

describe("normalizeBasepath", () => {
	it.each([
		[undefined, "/"],
		[null, "/"],
		["", "/"],
		["/", "/"],
		["/app", "/app"],
		["/app/", "/app"],
		["app", "/app"],
		["app/", "/app"],
		[" /app/ ", "/app"],
	])("normalizes %j to %s", (raw, expected) => {
		expect(normalizeBasepath(raw)).toBe(expected);
	});
});

describe("stripBasepath", () => {
	it.each([
		["/transactions", "/", "/transactions"],
		["/app/accounts/x", "/", "/app/accounts/x"],
		["/app", "/app", "/"],
		["/app/", "/app", "/"],
		["/app/accounts/x", "/app", "/accounts/x"],
		["/accounts/x", "/app", "/accounts/x"],
		["/apple", "/app", "/apple"],
		["/other", "/app", "/other"],
	])("strips %s under basepath %s to %s", (pathname, basepath, expected) => {
		expect(stripBasepath(pathname, basepath)).toBe(expected);
	});
});

describe("workspace router with basepath /app", () => {
	it("matches transactions under the mount", async () => {
		const router = await loadApp("/app/transactions");
		const match = router.state.matches[router.state.matches.length - 1]!;
		expect(match.routeId).toBe("/transactions");
		expect(
			router.state.matches.find((item) => item.staticData.page)?.staticData
				.page,
		).toBe("transactions");
		expect(router.state.location.pathname).toBe("/transactions");
		expect(router.state.location.publicHref).toBe("/app/transactions");
	});

	it("matches the nested account detail route and round-trips its href", async () => {
		const name = "abc123";
		const router = await loadApp(`/app/accounts/${name}`);
		const match = router.state.matches[router.state.matches.length - 1]!;
		expect(match.routeId).toBe("/accounts/$accountId");
		expect(match.params).toMatchObject({ accountId: name });
		expect(
			router.state.matches.find((item) => item.staticData.page)?.staticData
				.page,
		).toBe("accounts");
		const link = router.buildLocation({
			to: "/accounts/$accountId",
			params: { accountId: name },
		});
		expect(link.href.startsWith("/app/accounts/")).toBe(true);
		expect(link.pathname).toBe(`/accounts/${name}`);
		const reloaded = await loadApp(link.href);
		const reloadedMatch =
			reloaded.state.matches[reloaded.state.matches.length - 1]!;
		expect(reloadedMatch.routeId).toBe("/accounts/$accountId");
		expect(reloadedMatch.params).toMatchObject({ accountId: name });
	});

	it("canonicalizes the mount root to outlook while preserving search", async () => {
		const router = await loadApp("/app/?gmail=connected");
		// TanStack strips the basepath from the parsed pathname; the mounted
		// URL is carried by publicHref.
		expect(router.state.location.pathname).toBe("/outlook");
		expect(router.state.location.publicHref).toBe(
			"/app/outlook?gmail=connected",
		);
		expect(router.state.location.search).toMatchObject({
			gmail: "connected",
		});
	});

	it("canonicalizes search under the mount without double-prefixing", async () => {
		const router = await loadApp(
			"/app/accounts?editor=account&id=new&unrelated=value",
		);
		expect(router.state.location.pathname).toBe("/accounts");
		expect(router.state.location.publicHref).toBe(
			"/app/accounts?editor=account&id=new",
		);
		expect(router.state.location.search).toEqual({
			editor: "account",
			id: "new",
		});
	});

	it("navigates by location.pathname under the mount", async () => {
		const router = await loadApp("/app/accounts?editor=account&id=new");
		await router.navigate({
			to: router.state.location.pathname,
			search: {},
		});
		expect(router.state.location.pathname).toBe("/accounts");
		expect(router.state.location.publicHref).toBe("/app/accounts");
	});
});
