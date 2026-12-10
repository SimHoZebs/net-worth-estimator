import { expect, request, test, type Page } from "./base.ts";
import { FIXTURE_API } from "./fixture.ts";

// Summary refetches can outlive the final assertion. Drain their route
// handlers before Playwright disposes the page's API request context.
test.afterEach(async ({ page }) => {
	await page.unrouteAll({ behavior: "wait" });
});

const novemberPaycheck = {
	date: "2026-11-30",
	amount: 7449.65,
	received: false,
	statements: [
		{
			cardAccountId: "card-a",
			start: "2026-10-18",
			close: "2026-11-17",
			amount: 275.55,
			kind: "closed",
			outstanding: 275.55,
		},
		{
			cardAccountId: "card-b",
			start: "2026-10-20",
			close: "2026-11-19",
			amount: 2615.01,
			kind: "open",
			outstanding: 2615.01,
		},
	],
	billsPaid: 0,
	billsScheduled: 3963.57,
	bills: [
		{
			id: "housing",
			transactionId: null,
			actualDate: null,
			scheduleId: "housing",
			accountId: "checking",
			name: "housing",
			date: "2026-12-01",
			amount: 3963.57,
			status: "unpaid",
		},
	],
	savingsGoal: 500,
	left: 95.52,
	cashLow: 300.92,
	purchases: [],
	purchasesTotal: 0,
};

const decemberPaycheck = {
	date: "2026-12-30",
	amount: 7449.65,
	received: false,
	statements: [
		{
			cardAccountId: "card-a",
			start: "2026-11-18",
			close: "2026-12-17",
			amount: 0,
			kind: "open",
			outstanding: 0,
		},
		{
			cardAccountId: "card-b",
			start: "2026-11-20",
			close: "2026-12-19",
			amount: 0,
			kind: "scheduled",
			outstanding: 0,
		},
	],
	billsPaid: 0,
	billsScheduled: 0,
	bills: [],
	savingsGoal: 500,
	left: 6949.65,
	cashLow: 896.44,
	purchases: [],
	purchasesTotal: 0,
};

const ledger = {
	periodStart: "2026-10-30",
	nextPaycheck: "2026-11-30",
	forecastCashRoom: -20,
	effectiveCashAccountIds: ["checking"],
	effectiveCardAccountIds: [],
	effectiveBillScheduleIds: [],
	// Producer-shaped cash: due items sum to dueBeforeNextPaycheck, and
	// spare = available + paycheckToday - dueBefore ($392.00 - $91.08).
	cash: {
		available: 392,
		paycheckToday: null,
		dueBeforeNextPaycheck: 91.08,
		spare: 300.92,
		dueItems: [
			{
				kind: "bill",
				date: "2026-11-21",
				amount: 91.08,
				billId: "schedule:rent:2026-11-21",
				name: "rent",
			},
		],
	},
	paychecks: [novemberPaycheck, decemberPaycheck],
};

async function overrideSummary(
	page: Page,
	patch: Record<string, unknown> = {},
) {
	await page.route("**/v1/safe-spending-summary", async (route) => {
		const response = await route.fetch();
		const body = await response.json();
		await route.fulfill({
			status: response.status(),
			headers: response.headers(),
			json: { ...body, ...ledger, ...patch },
		});
	});
}

async function setMonthlySavingsGoal(monthlySavingsGoal: number) {
	const api = await request.newContext();
	try {
		const current = await api.get(`${FIXTURE_API}/v1/financial-profile`);
		expect(current.ok(), await current.text()).toBe(true);
		const { profile } = await current.json();
		const response = await api.put(`${FIXTURE_API}/v1/financial-profile`, {
			data: { ...profile, monthlySavingsGoal },
		});
		expect(response.ok(), await response.text()).toBe(true);
	} finally {
		await api.dispose();
	}
}

function countSettingsPuts(page: Page) {
	let count = 0;
	page.on("request", (request) => {
		if (
			new URL(request.url()).pathname === "/v1/safe-spending-settings" &&
			request.method() === "PUT"
		)
			count += 1;
	});
	return () => count;
}

test("paycheck budget uses header Save, native validation, and one complete request", async ({
	page,
}) => {
	await overrideSummary(page);
	await setMonthlySavingsGoal(500);
	await page.goto("/outlook");
	const putCount = countSettingsPuts(page);
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByTestId("spare-cash")).toBeVisible();
	await card.getByRole("button", { name: "Configure" }).click();
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const payday = drawer.getByLabel("Card payoff day of month");
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(
		drawer.getByText(
			/Monthly savings goal \$500\.00, split across each month's paychecks\./,
		),
	).toBeVisible();
	await expect(drawer.getByLabel("Savings goal per paycheck ($)")).toHaveCount(
		0,
	);
	await expect(
		drawer.getByRole("link", { name: "Update in About you" }),
	).toHaveAttribute("href", "/sources#about-you");
	expect(await drawer.getByLabel("Cycle start day").count()).toBe(0);
	await expect(save).toBeDisabled();
	await expect(drawer.getByText("Monthly budget", { exact: true })).toHaveCount(
		0,
	);
	await expect(
		drawer.getByRole("button", { name: "Save monthly budget" }),
	).toHaveCount(0);

	await payday.fill("32");
	await expect(save).toBeEnabled();
	await save.click();
	await expect(payday).toBeFocused();
	expect(
		await payday.evaluate(
			(input: HTMLInputElement) => input.validity.rangeOverflow,
		),
	).toBe(true);
	expect(putCount()).toBe(0);

	await payday.fill("30");
	await expect(save).toBeDisabled();
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);

	await payday.fill("29");
	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	const response = await saved;
	expect(response.ok()).toBe(true);
	expect(response.request().postDataJSON()).toMatchObject({
		cardPayoffDay: 29,
	});
	expect(response.request().postDataJSON()).not.toHaveProperty("cycleStartDay");
	expect(putCount()).toBe(1);
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
	await page.keyboard.press("Escape");
	await expect(
		card.getByRole("heading", { name: "Nov 30 paycheck", exact: true }),
	).toBeVisible();
	await expect(card.getByTestId("paycheck-from-income-2026-11-30")).toHaveText(
		"$595.52",
	);
});

test("mixed configuration changes persist across tabs and save once", async ({
	page,
}) => {
	await overrideSummary(page);
	const putCount = countSettingsPuts(page);
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const portfolio = drawer.getByRole("button", {
		name: /Investment portfolio/,
	});
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(portfolio).toHaveAttribute("aria-pressed", "false");
	await expect(save).toBeDisabled();

	await portfolio.click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");

	await drawer.getByRole("tab", { name: /Details/ }).click();
	await drawer.getByRole("tab", { name: /Configure/ }).click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	expect(putCount()).toBe(0);

	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	const response = await saved;
	expect(response.ok()).toBe(true);
	expect(response.request().postDataJSON().cashAccountIds).toHaveLength(2);
	expect(putCount()).toBe(1);
	await expect(save).toBeDisabled();
});
