import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FinancialProfile } from "@/api/contracts.ts";
import { suspendUserScope } from "@/auth/resourceScope.ts";
import type { Session } from "@/auth/sessionContext.ts";
import { acceptTestResource } from "@/mocks/resource.ts";
import { ok } from "@/mocks/fetch.ts";
import { resetServerQueryCache, serverQueryClient } from "./serverQuery.ts";
import { userResourceKey } from "./scopedState.ts";
import {
	financialProfileKey,
	resetFinancialProfile,
	useCitySearch,
	useFinancialProfile,
} from "./useFinancialProfile.ts";

const session: Session = {
	enabled: true,
	authenticated: true,
	allowed: true,
	resource: {
		id: "users/test",
		permissions: ["user:read", "user:write", "user:project"],
	},
	user: { subject: "test-owner", name: "Test Owner" },
};

const guestSession: Session = {
	...session,
	authenticated: false,
	resource: { id: "users/test", permissions: ["user:read"] },
};

const storedProfile: FinancialProfile = {
	city: {
		geonameId: 2988507,
		name: "Paris",
		region: "Île-de-France",
		countryCode: "FR",
		country: "France",
	},
	monthlySavingsGoal: 500,
	statedAnnualIncome: null,
	onboardedAt: null,
};

let profileGets = 0;
let citySearchUrls: string[] = [];
let putBodies: unknown[] = [];

function stubFetch() {
	return vi.fn(async (url: unknown, init?: RequestInit) => {
		const path = String(url);
		if (path.includes("/v1/cities")) {
			citySearchUrls.push(path);
			return ok({
				cities: [
					{
						geonameId: 2988507,
						name: "Paris",
						region: "Île-de-France",
						countryCode: "FR",
						country: "France",
					},
				],
			});
		}
		if (path.endsWith("/v1/financial-profile")) {
			if ((init?.method ?? "GET") !== "GET") {
				const body = JSON.parse(String(init?.body ?? "{}")) as FinancialProfile;
				putBodies.push(body);
				return ok({ profile: body, likelyIncome: null });
			}
			profileGets += 1;
			return ok({
				profile: storedProfile,
				likelyIncome: {
					annualEstimate: 75000,
					currency: "USD",
					merchant: "Acme Payroll",
					cadence: "monthly",
				},
			});
		}
		return ok({});
	});
}

beforeEach(() => {
	profileGets = 0;
	citySearchUrls = [];
	putBodies = [];
	acceptTestResource();
	resetServerQueryCache();
	resetFinancialProfile();
	vi.stubGlobal("fetch", stubFetch());
});

afterEach(() => {
	vi.unstubAllGlobals();
	suspendUserScope();
	resetFinancialProfile();
});

describe("useFinancialProfile", () => {
	it("loads and normalizes the scoped profile view", async () => {
		const { result } = renderHook(() => useFinancialProfile(session));
		await waitFor(() => expect(result.current.query.isSuccess).toBe(true));
		expect(result.current.profile).toEqual(storedProfile);
		expect(result.current.likelyIncome?.merchant).toBe("Acme Payroll");
		expect(result.current.isEnabled).toBe(true);
	});

	it("enables the read for the provisioned guest scope, which shares the goal with its summary", async () => {
		const { result } = renderHook(() => useFinancialProfile(guestSession));
		await waitFor(() => expect(result.current.query.isSuccess).toBe(true));
		expect(result.current.isEnabled).toBe(true);
		expect(result.current.profile?.monthlySavingsGoal).toBe(500);
	});

	it("never enables the query for a session that mismatches the scope", async () => {
		const before = profileGets;
		const mismatched: Session = {
			...session,
			user: { subject: "another-owner", name: "Another" },
		};
		const { result } = renderHook(() => useFinancialProfile(mismatched));
		await act(async () => {
			await new Promise((resolve) => setTimeout(resolve, 50));
		});
		expect(result.current.isEnabled).toBe(false);
		expect(profileGets).toBe(before);
	});

	it("PUTs the full profile object and invalidates the safe-spending summary", async () => {
		const summaryKey = [
			...userResourceKey("safe-spending-summary"),
			"rev",
		] as const;
		serverQueryClient().setQueryData(summaryKey, { revision: "rev" });
		const { result } = renderHook(() => useFinancialProfile(session));
		await waitFor(() => expect(result.current.query.isSuccess).toBe(true));

		const next: FinancialProfile = {
			...storedProfile,
			monthlySavingsGoal: 750,
		};
		await act(async () => {
			await result.current.saveProfile(next);
		});
		expect(putBodies).toEqual([next]);
		await waitFor(() =>
			expect(result.current.profile?.monthlySavingsGoal).toBe(750),
		);
		expect(serverQueryClient().getQueryState(summaryKey)?.isInvalidated).toBe(
			true,
		);
	});

	it("removes the cached profile synchronously when the scope is suspended", async () => {
		const { result } = renderHook(() => useFinancialProfile(session));
		await waitFor(() => expect(result.current.query.isSuccess).toBe(true));
		const key = financialProfileKey();
		expect(serverQueryClient().getQueryData(key)).toBeTruthy();
		act(() => suspendUserScope());
		expect(serverQueryClient().getQueryData(key)).toBeUndefined();
	});
});

describe("useCitySearch debounce", () => {
	it("waits 250 ms, fetches once for the final text, and skips short queries", async () => {
		const { result, rerender } = renderHook(
			({ text }: { text: string }) => useCitySearch(text, session),
			{ initialProps: { text: "P" } },
		);
		await act(async () => {
			await new Promise((resolve) => setTimeout(resolve, 300));
		});
		expect(citySearchUrls).toEqual([]);

		rerender({ text: "Pa" });
		rerender({ text: "Par" });
		expect(citySearchUrls).toEqual([]);
		await waitFor(() => expect(result.current.cities).toHaveLength(1), {
			timeout: 3000,
		});
		expect(citySearchUrls).toHaveLength(1);
		expect(citySearchUrls[0]).toContain("q=Par");
	});
});
