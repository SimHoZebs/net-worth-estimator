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

test("safe spending separates spare cash and paycheck left", async ({
	page,
}) => {
	await page.setViewportSize({ width: 360, height: 800 });
	await overrideSummary(page);
	// Monthly goal $500 with one paycheck dated in each month (Nov 30 and
	// Dec 30 below) gives a $500 share per paycheck.
	await setMonthlySavingsGoal(500);
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByRole("region", { name: "Spare cash" })).toBeVisible();
	await expect(card.getByTestId("spare-cash")).toHaveText("$300.92");
	// Spare cash is a text caption; there is no bar.
	await expect(card.getByTestId("spare-cash-graph")).toHaveCount(0);
	await expect(
		card.getByText("Cash $392.00 · Due before Nov 30 $91.08", { exact: true }),
	).toBeVisible();
	// Every shown paycheck lists open card cycles + bills at once; no
	// Previous/Next stepping.
	await expect(
		card.getByRole("heading", { name: "Nov 30 paycheck", exact: true }),
	).toBeVisible();
	await expect(
		card.getByRole("heading", { name: "Dec 30 paycheck", exact: true }),
	).toBeVisible();
	// Left for card spending: From income beside After savings goal.
	await expect(card.getByTestId("paycheck-from-income-2026-11-30")).toHaveText(
		"$595.52",
	);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"$95.52",
	);
	await expect(card.getByTestId("paycheck-from-income-2026-12-30")).toHaveText(
		"$7,449.65",
	);
	await expect(card.getByTestId("paycheck-left-2026-12-30")).toHaveText(
		"$6,949.65",
	);
	await expect(card.getByTestId("card-cycle-card-b-2026-11-19")).toBeVisible();
	await expect(card.getByTestId("card-cycle-card-a-2026-12-17")).toBeVisible();
	await expect(card.getByRole("button", { name: "Next paycheck" })).toHaveCount(
		0,
	);
	await expect(
		card.getByRole("button", { name: "Previous paycheck" }),
	).toHaveCount(0);
	expect(await card.getByText("Cycle budget").count()).toBe(0);
	expect(await card.getByText("Next cycle spending").count()).toBe(0);
	await expect(
		card.getByText("Drops to −$20.00 before a later payment"),
	).toBeVisible();
	await expect(card.getByTestId("cash-on-hand")).toHaveCount(0);

	expect(await card.evaluate((node) => node.scrollWidth)).toBeLessThanOrEqual(
		await card.evaluate((node) => node.clientWidth),
	);
	await card
		.getByRole("button", {
			name: /^Details(?:\s+\d+)?$/,
		})
		.click();
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	await expect(drawer.getByText("Oct 30, 2026 – Nov 30, 2026")).toBeVisible();
	const heading = drawer.getByRole("heading", {
		name: "Spending on open statements",
	});
	const sort = drawer.getByRole("button", {
		name: /^Sort transactions:/,
	});
	const headingBox = await heading.boundingBox();
	const sortBox = await sort.boundingBox();
	expect(headingBox).not.toBeNull();
	expect(sortBox).not.toBeNull();
	expect(sortBox!.x).toBeGreaterThan(headingBox!.x);
	expect(headingBox!.y).toBeLessThan(sortBox!.y + sortBox!.height);
	expect(sortBox!.y).toBeLessThan(headingBox!.y + headingBox!.height);
	expect(sortBox!.x + sortBox!.width).toBeLessThanOrEqual(360);
	expect(await drawer.evaluate((node) => node.scrollWidth)).toBeLessThanOrEqual(
		await drawer.evaluate((node) => node.clientWidth),
	);
});

test("an unknown paycheck leaves left for card spending unknown without hiding payment details", async ({
	page,
}) => {
	await overrideSummary(page, {
		paychecks: [
			{
				...novemberPaycheck,
				amount: null,
				statements: novemberPaycheck.statements.map((statement) => ({
					...statement,
					amount: null,
				})),
				billsPaid: null,
				billsScheduled: null,
				left: null,
			},
		],
	});
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(
		card.getByRole("heading", { name: "Nov 30 paycheck", exact: true }),
	).toBeVisible();
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"Unavailable",
	);
	await expect(card.getByTestId("spare-cash")).toHaveText("$300.92");
	await card.getByRole("button", { name: "Details" }).click();
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	await expect(drawer.getByText("Oct 30, 2026 – Nov 30, 2026")).toBeVisible();
	await expect(
		drawer.getByRole("heading", { name: "Spending on open statements" }),
	).toBeVisible();
	await expect(
		drawer.getByText("No spending on open statements yet."),
	).toBeVisible();
});

test("missing and negative amounts leave independently known evidence visible", async ({
	page,
}) => {
	await overrideSummary(page, {
		cash: {
			available: null,
			paycheckToday: null,
			dueBeforeNextPaycheck: null,
			spare: null,
			dueItems: [],
		},
		reasons: ["cash-baseline-missing"],
		paychecks: [
			{
				...novemberPaycheck,
				amount: 7244.13,
				left: -110,
				cashLow: null,
			},
		],
		forecastCashRoom: -80,
	});
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByTestId("spare-cash")).toHaveText(
		"Cash balance missing",
	);
	// independently known evidence stays visible; spending inside the
	// savings goal shifts savings, not card-spending room
	await expect(card.getByTestId("paycheck-from-income-2026-11-30")).toHaveText(
		"$390.00",
	);
	await expect(
		card.getByTestId("paycheck-from-income-2026-11-30"),
	).not.toHaveClass(/text-danger-text/);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"−$110.00",
	);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveClass(
		/text-warning-text/,
	);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).not.toHaveClass(
		/text-danger-text/,
	);
	await expect(card.getByTestId("card-cycle-card-b-2026-11-19")).toBeVisible();
	await expect(
		card.getByText("Short by $80.00 before a scheduled payment"),
	).toBeVisible();
});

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
	const checking = drawer.getByRole("button", { name: /Everyday checking/ });
	const portfolio = drawer.getByRole("button", {
		name: /Investment portfolio/,
	});
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(drawer.getByLabel("Savings goal per paycheck ($)")).toHaveCount(
		0,
	);
	// The automatic cash set must be resolved before toggling, or the first
	// click collapses against an empty set and drops the checking account.
	await expect(checking).toHaveAttribute("aria-pressed", "true");
	await expect(portfolio).toHaveAttribute("aria-pressed", "false");
	await expect(save).toBeDisabled();

	await portfolio.click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(1);
	await expect(save).toBeEnabled();
	expect(putCount()).toBe(0);

	await portfolio.click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "false");
	await expect(portfolio.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
	await portfolio.click();

	await drawer.getByRole("tab", { name: /Details/ }).click();
	await expect(
		drawer.getByRole("button", { name: "Save", exact: true }),
	).toHaveCount(0);
	await drawer.getByRole("tab", { name: /Configure/ }).click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(1);
	expect(putCount()).toBe(0);

	await page.keyboard.press("Escape");
	const confirm = page.getByRole("alertdialog", {
		name: "Discard changes?",
	});
	await expect(confirm).toBeVisible();
	await confirm.getByRole("button", { name: "Continue editing" }).click();
	await expect(drawer).toBeVisible();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");

	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	const response = await saved;
	expect(response.ok()).toBe(true);
	const body = response.request().postDataJSON();
	expect(body.cashAccountIds).toHaveLength(2);
	expect(putCount()).toBe(1);
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
});

test("URL-restored Configure waits for saved settings before enabling edits", async ({
	page,
}) => {
	await overrideSummary(page);
	const api = await request.newContext();
	try {
		const response = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
			data: {
				cardPayoffDay: 15,
				cardAccountIds: null,
				cashAccountIds: ["checking"],
				incomeScheduleIds: [],
				billScheduleIds: null,
			},
		});
		expect(response.ok(), await response.text()).toBe(true);
	} finally {
		await api.dispose();
	}

	let releaseSettings!: () => void;
	const settingsReady = new Promise<void>((resolve) => {
		releaseSettings = resolve;
	});
	await page.route("**/v1/safe-spending-settings", async (route) => {
		if (route.request().method() !== "GET") {
			await route.continue();
			return;
		}
		const response = await route.fetch();
		await settingsReady;
		await route.fulfill({ response });
	});

	try {
		const putCount = countSettingsPuts(page);
		await page.goto("/outlook?detail=safe-spending&tab=configure");
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		const payday = drawer.getByLabel("Card payoff day of month");
		const checking = drawer.getByRole("button", { name: /Everyday checking/ });
		const save = drawer.getByRole("button", { name: "Save", exact: true });
		await expect(payday).toBeDisabled();
		await expect(checking).toBeDisabled();
		await expect(save).toBeDisabled();
		expect(putCount()).toBe(0);

		releaseSettings();
		await expect(payday).toHaveValue("15");
		await expect(checking).toHaveAttribute("aria-pressed", "true");
		await expect(payday).toBeEnabled();
		await expect(save).toBeDisabled();

		await payday.fill("20");
		await expect(save).toBeEnabled();
		const saved = page.waitForResponse(
			(response) =>
				new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
				response.request().method() === "PUT",
		);
		await save.click();
		const response = await saved;
		expect(response.ok()).toBe(true);
		expect(response.request().postDataJSON()).toMatchObject({
			cardPayoffDay: 20,
			cashAccountIds: ["checking"],
		});
		expect(putCount()).toBe(1);
	} finally {
		releaseSettings();
	}
});

test("failed save and recovery keep the modal draft mounted for retry", async ({
	page,
}) => {
	await overrideSummary(page);
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const payday = drawer.getByLabel("Card payoff day of month");
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(payday).toHaveValue("30");

	let failPut = true;
	let failGet = true;
	await page.route("**/v1/safe-spending-settings", async (route) => {
		if (route.request().method() === "PUT" && failPut) {
			failPut = false;
			await route.fulfill({
				status: 500,
				contentType: "application/json",
				body: JSON.stringify({
					title: "Your changes could not be saved. Try again.",
				}),
			});
			return;
		}
		if (route.request().method() === "GET" && failGet) {
			failGet = false;
			await route.fulfill({
				status: 500,
				contentType: "application/json",
				body: JSON.stringify({
					title: "Your saved settings could not be reloaded. Try again.",
				}),
			});
			return;
		}
		await route.continue();
	});

	await payday.fill("29");
	await expect(save).toBeEnabled();
	const failed = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	expect((await failed).status()).toBe(500);

	await expect(drawer).toBeVisible();
	await expect(payday).toHaveValue("29");
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(1);
	await expect(
		drawer.getByText(
			"Changes were not saved. Review the values and try again.",
		),
	).toBeVisible();
	await expect(save).toBeEnabled();
	await expect(
		drawer.getByText("Budget settings could not be loaded."),
	).toHaveCount(0);

	const retried = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	const response = await retried;
	expect(response.ok()).toBe(true);
	expect(response.request().postDataJSON()).toMatchObject({
		cardPayoffDay: 29,
	});
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
});

test("pending save status stays visible after switching tabs", async ({
	page,
}) => {
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const payday = drawer.getByLabel("Card payoff day of month");
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	const close = drawer.getByRole("button", { name: "Close", exact: true });
	await payday.fill("28");

	let releasePut!: () => void;
	const putReady = new Promise<void>((resolve) => {
		releasePut = resolve;
	});
	await page.route("**/v1/safe-spending-settings", async (route) => {
		if (route.request().method() !== "PUT") {
			await route.continue();
			return;
		}
		await putReady;
		await route.continue();
	});

	try {
		const saved = page.waitForResponse(
			(response) =>
				new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
				response.request().method() === "PUT",
		);
		await save.click();
		await expect(drawer.getByText("Saving changes…")).toBeVisible();
		await expect(close).toBeDisabled();

		await drawer.getByRole("tab", { name: /Details/ }).click();
		await expect(drawer.getByText("Saving changes…")).toBeVisible();
		await expect(close).toBeDisabled();
		await expect(
			drawer.getByRole("button", { name: "Save", exact: true }),
		).toHaveCount(0);

		releasePut();
		expect((await saved).ok()).toBe(true);
		await expect(drawer.getByText("Saving changes…")).toHaveCount(0);
		await expect(close).toBeEnabled();
	} finally {
		releasePut();
	}
});
