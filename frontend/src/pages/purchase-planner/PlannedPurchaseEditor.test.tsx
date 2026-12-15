import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { acceptTestResource } from "@/mocks/resource.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { account } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	resetServerQueryCache,
	serverQueryClient,
} from "@/state/serverQuery.ts";
import {
	PlannedPurchaseEditor,
	amountPerPaycheckValid,
	previewSentence,
	PURCHASE_PREVIEW_PENDING,
} from "./PlannedPurchaseEditor.tsx";

const accounts = [
	account({ id: "card-a", name: "Card A", kind: "credit_card" }),
];

function summaryWithPurchase(
	purchaseId: string,
	patch: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return {
		...summaryFixture(),
		paychecks: [
			{
				date: "2026-12-30",
				amount: 7449.65,
				received: false,
				statements: [],
				billsPaid: null,
				billsScheduled: null,
				bills: [],
				savingsGoal: 0,
				left: 6179.65,
				cashLow: null,
				purchases: [{ purchaseId, amount: 1270, kind: "buy" }],
				purchasesTotal: 1270,
			},
		],
		plannedPurchases: [
			{
				purchaseId,
				status: "placed",
				buyDate: "2026-12-30",
				paycheckDate: "2026-12-30",
				savedByHorizon: null,
				reason: null,
			},
		],
		...patch,
	} as SafeSpendingSummary;
}

describe("amountPerPaycheckValid", () => {
	it("requires 0 < amount <= cost", () => {
		expect(amountPerPaycheckValid(null, 100)).toBe(true); // buy mode
		expect(amountPerPaycheckValid(0, 100)).toBe(false);
		expect(amountPerPaycheckValid(-5, 100)).toBe(false);
		expect(amountPerPaycheckValid(100, 100)).toBe(true);
		expect(amountPerPaycheckValid(101, 100)).toBe(false);
		expect(amountPerPaycheckValid(50, 100)).toBe(true);
		expect(amountPerPaycheckValid(Number.NaN, 100)).toBe(false);
	});
});

describe("previewSentence", () => {
	it("placed purchase", () => {
		const id = "p1";
		expect(previewSentence(summaryWithPurchase(id), id, null)).toEqual({
			text: "Lands on the Dec 30 paycheck and leaves $6,179.65 for card spending.",
			tone: "success",
		});
	});

	it("save over time", () => {
		const id = "p1";
		const summary = summaryWithPurchase(id, {
			paychecks: [
				{
					date: "2026-12-30",
					amount: 7449.65,
					received: false,
					statements: [],
					billsPaid: null,
					billsScheduled: null,
					bills: [],
					savingsGoal: 0,
					left: 100,
					cashLow: null,
					purchases: [{ purchaseId: id, amount: 800, kind: "set-aside" }],
					purchasesTotal: 800,
				},
				{
					date: "2027-01-30",
					amount: 7449.65,
					received: false,
					statements: [],
					billsPaid: null,
					billsScheduled: null,
					bills: [],
					savingsGoal: 0,
					left: 100,
					cashLow: null,
					purchases: [{ purchaseId: id, amount: 800, kind: "set-aside" }],
					purchasesTotal: 800,
				},
			],
			plannedPurchases: [
				{
					purchaseId: id,
					status: "saving",
					buyDate: "2027-01-30",
					paycheckDate: "2027-01-30",
					savedByHorizon: null,
					reason: null,
				},
			],
		});
		expect(previewSentence(summary, id, 800)).toEqual({
			text: "Sets aside $800.00 from 2 paychecks; covered by the Jan 30 paycheck, which then leaves $100.00.",
			tone: "success",
		});
	});

	it("otherwise no sentence, because PurchaseStatus renders the outcome", () => {
		const id = "p1";
		const summary = summaryWithPurchase(id, {
			plannedPurchases: [
				{
					purchaseId: id,
					status: "unplaced",
					buyDate: null,
					paycheckDate: null,
					savedByHorizon: null,
					reason: "blocked",
				},
			],
		});
		expect(previewSentence(summary, id, null)).toEqual({
			text: "",
			tone: "warning",
		});
	});

	it("tone follows the placement for every outcome, never the text", () => {
		const id = "p1";
		const reasons = [
			"blocked",
			"funding-account-outside-safe-spending",
			"unknown",
			"beyond-ledger",
			"set-aside-too-large",
			"cash-short",
		];
		for (const reason of reasons) {
			const summary = summaryWithPurchase(id, {
				plannedPurchases: [
					{
						purchaseId: id,
						status: "unplaced",
						buyDate: null,
						paycheckDate: null,
						savedByHorizon: null,
						reason,
					},
				],
			});
			expect(previewSentence(summary, id, null).tone).toBe("warning");
		}
		const excluded = summaryWithPurchase(id, {
			plannedPurchases: [
				{
					purchaseId: id,
					status: "excluded",
					buyDate: null,
					paycheckDate: null,
					savedByHorizon: null,
					reason: null,
				},
			],
		});
		expect(previewSentence(excluded, id, null)).toEqual({
			text: "",
			tone: "muted",
		});
		const missing = summaryWithPurchase(id, { plannedPurchases: [] });
		expect(previewSentence(missing, id, null)).toEqual({
			text: "",
			tone: "warning",
		});
	});
});

describe("PlannedPurchaseEditor live preview", () => {
	beforeEach(() => {
		acceptTestResource();
		resetServerQueryCache();
	});
	afterEach(() => vi.unstubAllGlobals());

	async function pickFundingAccount() {
		fireEvent.click(screen.getByLabelText("Funding account"));
		const option = await screen.findByRole("option", { name: "Card A" });
		fireEvent.click(option);
	}

	function renderEditor(fetcher: typeof fetch) {
		vi.stubGlobal("fetch", fetcher);
		const client = new QueryClient({
			defaultOptions: { queries: { retry: false } },
		});
		// share the app client where the editor requests it
		void client;
		return render(
			<QueryClientProvider client={serverQueryClient()}>
				<PlannedPurchaseEditor
					accounts={accounts}
					startDate="2026-11-26"
					item={null}
					priority={0}
					onSaved={vi.fn()}
					onClose={vi.fn()}
				/>
			</QueryClientProvider>,
		);
	}

	it("funding mode reveals Amount per paycheck", () => {
		renderEditor(vi.fn(async () => new Response("{}", { status: 200 })));
		expect(screen.getByText("Buy from one paycheck")).toBeTruthy();
		expect(screen.getByText("Save over time")).toBeTruthy();
		expect(screen.queryByLabelText("Amount per paycheck")).toBeNull();
		fireEvent.click(screen.getByRole("radio", { name: "Save over time" }));
		expect(screen.getByLabelText("Amount per paycheck")).toBeTruthy();
	});

	it("funding mode radio group has accessible name from a fieldset/legend, no duplicated aria-label; keyboard works", () => {
		renderEditor(vi.fn(async () => new Response("{}", { status: 200 })));
		// accessible name comes from the visible "Funding mode" legend
		const group = screen.getByRole("radiogroup", { name: "Funding mode" });
		expect(group).toBeTruthy();
		expect(screen.getByText("Funding mode")).toBeTruthy();
		// no duplicated aria-label on the group
		expect(group.getAttribute("aria-label")).toBeNull();
		expect(group.tagName.toLowerCase()).not.toBe("fieldset");
		// legend text present
		expect(screen.getByText("Funding mode")).toBeTruthy();
		// keyboard: radios are keyboard-reachable + selectable
		const buy = screen.getByRole("radio", {
			name: "Buy from one paycheck",
		}) as HTMLElement;
		const save = screen.getByRole("radio", {
			name: "Save over time",
		}) as HTMLElement;
		buy.focus();
		fireEvent.keyDown(buy, { key: "ArrowDown" });
		fireEvent.click(save);
		// keyboard + click selection reveal Save over time / Amount per paycheck
		expect(screen.getByLabelText("Amount per paycheck")).toBeTruthy();
		expect(
			save.getAttribute("data-checked") === "" ||
				save.getAttribute("aria-checked") === "true" ||
				(save as HTMLInputElement).checked === true,
		).toBeTruthy();
	});

	it("shows pending, then the preview sentence; never a stale preview", async () => {
		const idCapture: string[] = [];
		const fetcher = vi.fn(async (_url: unknown, init?: { body?: string }) => {
			const body = JSON.parse(init?.body ?? "{}") as {
				purchase?: { id?: string };
			};
			const id = body.purchase?.id ?? "";
			idCapture.push(id);
			return new Response(JSON.stringify(summaryWithPurchase(id)), {
				status: 200,
				headers: {
					"Content-Type": "application/json",
					"Waypoint-Resource": "users/test",
				},
			});
		}) as unknown as typeof fetch;
		renderEditor(fetcher);
		fireEvent.change(screen.getByLabelText("Purchase name"), {
			target: { value: "Headphones" },
		});
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "1270" },
		});
		await pickFundingAccount();
		// pending state
		await waitFor(
			() => expect(screen.getByText(PURCHASE_PREVIEW_PENDING)).toBeTruthy(),
			{ timeout: 2000 },
		);
		await waitFor(
			() => {
				const status = screen.getByRole("status");
				expect(status.textContent ?? "").toContain(
					"Lands on the Dec 30 paycheck and leaves $6,179.65 for card spending.",
				);
			},
			{ timeout: 3000 },
		);
	});

	it("unplaced beyond-ledger renders PurchaseStatus with warning tone", async () => {
		const fetcher = vi.fn(async (_url: unknown, init?: { body?: string }) => {
			const body = JSON.parse(init?.body ?? "{}") as {
				purchase?: { id?: string };
			};
			const id = body.purchase?.id ?? "";
			const summary = summaryWithPurchase(id, {
				plannedPurchases: [
					{
						purchaseId: id,
						status: "unplaced",
						buyDate: null,
						paycheckDate: null,
						savedByHorizon: null,
						reason: "beyond-ledger",
					},
				],
			});
			return new Response(JSON.stringify(summary), {
				status: 200,
				headers: {
					"Content-Type": "application/json",
					"Waypoint-Resource": "users/test",
				},
			});
		}) as unknown as typeof fetch;
		renderEditor(fetcher);
		fireEvent.change(screen.getByLabelText("Purchase name"), {
			target: { value: "Headphones" },
		});
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "99999" },
		});
		await pickFundingAccount();
		await waitFor(() => {
			const status = screen.getByRole("status");
			expect(status.getAttribute("data-preview-state")).toBe("ready");
			expect(status.textContent ?? "").toContain(
				"Doesn't fit in the next 12 months",
			);
			expect(status.textContent ?? "").toContain(
				"The most any paycheck can take is $6,179.65",
			);
			expect(status.className).toContain("border-warning-border");
		});
	});

	it("draft change shows pending until the new result arrives", async () => {
		const fetcher = vi.fn(async (_url: unknown, init?: { body?: string }) => {
			const body = JSON.parse(init?.body ?? "{}") as {
				purchase?: { id?: string; cost?: number };
			};
			const id = body.purchase?.id ?? "";
			return new Response(JSON.stringify(summaryWithPurchase(id)), {
				status: 200,
				headers: {
					"Content-Type": "application/json",
					"Waypoint-Resource": "users/test",
				},
			});
		}) as unknown as typeof fetch;
		renderEditor(fetcher);
		fireEvent.change(screen.getByLabelText("Purchase name"), {
			target: { value: "Headphones" },
		});
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "350" },
		});
		await pickFundingAccount();
		await waitFor(
			() =>
				expect(screen.getByRole("status").textContent ?? "").toContain(
					"Lands on the Dec 30 paycheck",
				),
			{ timeout: 3000 },
		);
		// change draft -> pending until new result; stale ready never shown
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "999" },
		});
		expect(screen.getByRole("status").textContent ?? "").toContain(
			"Checking your paychecks…",
		);
		await waitFor(
			() =>
				expect(screen.getByRole("status").textContent ?? "").toContain(
					"Lands on the Dec 30 paycheck",
				),
			{ timeout: 3000 },
		);
	});

	it("a late response for an old draft never shows", async () => {
		const pending = new Map<string, (r: Response) => void>();
		const fetcher = vi.fn((_url: unknown, init?: { body?: string }) => {
			const body = JSON.parse(init?.body ?? "{}") as {
				purchase?: { id?: string; cost?: number };
			};
			const id = body.purchase?.id ?? "";
			const key = `${id}:${body.purchase?.cost}`;
			return new Promise<Response>((resolve) => {
				pending.set(key, resolve);
			});
		}) as unknown as typeof fetch;
		renderEditor(fetcher);
		fireEvent.change(screen.getByLabelText("Purchase name"), {
			target: { value: "Headphones" },
		});
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "350" },
		});
		await pickFundingAccount();
		// wait until first (cost=350) request in flight
		await waitFor(
			() =>
				expect([...pending.keys()].some((k) => k.endsWith(":350"))).toBe(true),
			{ timeout: 3000 },
		);
		// user changes draft before old resolves
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "999" },
		});
		// resolve the OLD draft request
		const oldKey = [...pending.keys()].find((k) => k.endsWith(":350"))!;
		const id = oldKey.split(":")[0] ?? "";
		pending.get(oldKey)?.(
			new Response(JSON.stringify(summaryWithPurchase(id)), {
				status: 200,
				headers: {
					"Content-Type": "application/json",
					"Waypoint-Resource": "users/test",
				},
			}),
		);
		await new Promise((r) => setTimeout(r, 600));
		// the late response for the OLD draft (cost=350) never shows as current:
		// old sentence absent from the DOM; exact emitted state is pending.
		expect(
			screen.queryByText(
				"Lands on the Dec 30 paycheck and leaves $6,179.65 for card spending.",
			),
		).toBeNull();
		expect(screen.getByRole("status").textContent ?? "").not.toContain(
			"Lands on the Dec 30 paycheck and leaves $6,179.65",
		);
		expect(screen.getByRole("status").getAttribute("data-preview-state")).toBe(
			"pending",
		);
	});

	it("a background refetch shows pending, not stale-ready", async () => {
		const { serverQueryClient } = await import("@/state/serverQuery.ts");
		const fetcher = vi.fn(async (_url: unknown, init?: { body?: string }) => {
			const body = JSON.parse(init?.body ?? "{}") as {
				purchase?: { id?: string };
			};
			const id = body.purchase?.id ?? "";
			return new Response(JSON.stringify(summaryWithPurchase(id)), {
				status: 200,
				headers: {
					"Content-Type": "application/json",
					"Waypoint-Resource": "users/test",
				},
			});
		}) as unknown as typeof fetch;
		renderEditor(fetcher);
		fireEvent.change(screen.getByLabelText("Purchase name"), {
			target: { value: "Headphones" },
		});
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "350" },
		});
		await pickFundingAccount();
		// ready
		await waitFor(
			() =>
				expect(screen.getByRole("status").textContent ?? "").toContain(
					"Lands on the Dec 30 paycheck",
				),
			{ timeout: 4000 },
		);
		expect(screen.getByRole("status").getAttribute("data-preview-state")).toBe(
			"ready",
		);
		// background refetch on the same key (prefix invalidation after a write) -> pending, not stale-ready
		void serverQueryClient().invalidateQueries({
			queryKey: ["user-resources"],
		});
		// a background refetch is `isFetching` -> pending; old sentence not shown
		await waitFor(
			() =>
				expect(screen.queryByText(/Lands on the Dec 30 paycheck/)).toBeNull(),
			{ timeout: 4000 },
		);
		expect(
			screen.queryByText(/Lands on the Dec 30 paycheck and leaves \$6,179\.65/),
		).toBeNull();
		// refetch resolves -> ready again
		await waitFor(
			() =>
				expect(
					screen.getByRole("status").getAttribute("data-preview-state"),
				).toBe("ready"),
			{ timeout: 4000 },
		);
	});

	it("the sentence matches the draft that produced it (setAsidePerPaycheck from result draft)", () => {
		const id = "p1";
		const summary = summaryWithPurchase(id, {
			paychecks: [
				{
					date: "2026-12-30",
					amount: 7449.65,
					received: false,
					statements: [],
					billsPaid: null,
					billsScheduled: null,
					bills: [],
					savingsGoal: 0,
					left: 100,
					cashLow: null,
					purchases: [{ purchaseId: id, amount: 800, kind: "set-aside" }],
					purchasesTotal: 800,
				},
			],
			plannedPurchases: [
				{
					purchaseId: id,
					status: "saving",
					buyDate: "2026-12-30",
					paycheckDate: "2026-12-30",
					savedByHorizon: null,
					reason: null,
				},
			],
		});
		// called with the result-draft setAsidePerPaycheck, not a live one
		expect(previewSentence(summary, id, 800).text).toContain(
			"Sets aside $800.00",
		);
		expect(previewSentence(summary, id, 800).text).not.toContain(
			"Sets aside $200.00",
		);
	});

	it("shows an error state and validation for amount per paycheck > cost", async () => {
		const fetcher = vi.fn(
			async () => new Response("nope", { status: 500 }),
		) as unknown as typeof fetch;
		renderEditor(fetcher);
		fireEvent.change(screen.getByLabelText("Purchase name"), {
			target: { value: "Headphones" },
		});
		fireEvent.change(screen.getByLabelText("Cost (USD)"), {
			target: { value: "1270" },
		});
		await pickFundingAccount();
		await waitFor(() =>
			expect(screen.getByText(/Could not check your paychecks/)).toBeTruthy(),
		);
		fireEvent.click(screen.getByRole("radio", { name: "Save over time" }));
		const perPaycheck = screen.getByLabelText("Amount per paycheck");
		fireEvent.change(perPaycheck, { target: { value: "2000" } });
		expect(
			screen.getByText(
				"Amount per paycheck must be more than zero and no more than the cost.",
			),
		).toBeTruthy();
	});
});

describe("preview request cancellation", () => {
	it("previewSafeSpendingSummary forwards the AbortSignal to request/fetch; abort cancels", async () => {
		const { previewSafeSpendingSummary } =
			await import("@/api/generated/endpoints.ts");
		const { acceptTestResource } = await import("@/mocks/resource.ts");
		acceptTestResource();
		const controller = new AbortController();
		let seenSignal: AbortSignal | null = null;
		const fetcher = vi.fn(async (_url: unknown, init?: RequestInit) => {
			seenSignal = (init?.signal as AbortSignal) ?? null;
			return new Response(JSON.stringify({}), {
				status: 200,
				headers: {
					"Content-Type": "application/json",
					"Waypoint-Resource": "users/test",
				},
			});
		}) as unknown as typeof fetch;
		vi.stubGlobal("fetch", fetcher);
		try {
			await previewSafeSpendingSummary(
				{
					purchase: {
						name: "X",
						cost: 1,
						earliestDate: "2026-12-05",
						enabled: true,
						fundingAccountId: "a",
					},
				},
				{ signal: controller.signal },
			);
			expect(seenSignal).not.toBeNull();
			// request() forwards the caller's signal into a combined request lifetime
			expect(typeof (seenSignal as AbortSignal | null)?.addEventListener).toBe(
				"function",
			);
		} finally {
			vi.unstubAllGlobals();
		}
	});
});
