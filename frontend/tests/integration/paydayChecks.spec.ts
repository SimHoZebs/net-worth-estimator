import { expect, request, test, type Page } from "./base.ts";
import { FIXTURE_API } from "./fixture.ts";

// Summary refetches can outlive the final assertion. Drain their route
// handlers before Playwright disposes the page's API request context.
test.afterEach(async ({ page }) => {
	await page.unrouteAll({ behavior: "wait" });
});

const novemberPaycheck = {
	date: "2026-11-30",
	periodEnd: "2026-12-29",
	amount: 7449.65,
	received: false,
	statements: [
		{
			cardAccountId: "card-a",
			start: "2026-10-18",
			close: "2026-11-17",
			payoffDate: "2026-11-30",
			amount: 275.55,
			kind: "closed",
		},
		{
			cardAccountId: "card-b",
			start: "2026-10-20",
			close: "2026-11-19",
			payoffDate: "2026-11-30",
			amount: 2615.01,
			kind: "open",
		},
	],
	billsTotal: 3963.57,
	billIds: ["housing"],
	savingsGoal: 500,
	left: 95.52,
};

const decemberPaycheck = {
	date: "2026-12-30",
	periodEnd: "2027-01-29",
	amount: 7449.65,
	received: false,
	statements: [
		{
			cardAccountId: "card-a",
			start: "2026-11-18",
			close: "2026-12-17",
			payoffDate: "2026-12-30",
			amount: 0,
			kind: "open",
		},
		{
			cardAccountId: "card-b",
			start: "2026-11-20",
			close: "2026-12-19",
			payoffDate: "2026-12-30",
			amount: 0,
			kind: "scheduled",
		},
	],
	billsTotal: 0,
	billIds: [],
	savingsGoal: 500,
	left: 6949.65,
};

const ledger = {
	periodStart: "2026-10-30",
	nextPaycheck: "2026-11-30",
	paidThisPeriod: 175,
	stillToPayThisPeriod: 4054.65,
	forecastCashRoom: -20,
	effectiveCashAccountIds: ["checking"],
	effectiveCardAccountIds: [],
	effectiveBillScheduleIds: [],
	cash: {
		available: 392,
		nextPaycheck: "2026-11-30",
		dueBeforeNextPaycheck: 91.08,
		spare: 300.92,
	},
	paychecks: [novemberPaycheck, decemberPaycheck],
	bills: [
		{
			id: "rent",
			date: "2026-10-28",
			actualDate: "2026-11-02",
			status: "paid",
			name: "Synthetic rent",
			amount: 175,
			accountId: "checking",
			scheduleId: null,
			transactionId: null,
		},
	],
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

async function setSavingsTarget(savingsTarget: number) {
	const api = await request.newContext();
	try {
		const response = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
			data: {
				cardPayoffDay: 30,
				savingsTarget,
				cardAccountIds: null,
				cashAccountIds: null,
				incomeScheduleIds: [],
				billScheduleIds: null,
			},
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

test("safe spending separates spare cash, paycheck left, and payment progress", async ({
	page,
}) => {
	await page.setViewportSize({ width: 360, height: 800 });
	await overrideSummary(page);
	await setSavingsTarget(500);
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByRole("region", { name: "Spare cash" })).toBeVisible();
	await expect(card.getByTestId("spare-cash")).toHaveText("$300.92");
	await expect(card.getByText("Cash $392.00 · Due before the")).toBeVisible();
	await expect(card.getByText("paycheck $91.08")).toBeVisible();
	await expect(
		card.getByRole("heading", { name: "Nov 30 paycheck", exact: true }),
	).toBeVisible();
	await expect(card.getByTestId("paycheck-amount-2026-11-30")).toHaveText(
		"$7,449.65",
	);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"$95.52",
	);
	await expect(card.getByTestId("paycheck-graph-2026-11-30")).toBeVisible();
	await expect(card.getByTestId("paycheck-graph-2026-12-30")).toBeVisible();
	await expect(
		card.getByRole("img", {
			name: /Nov 30 paycheck \$7,449\.65.*Left \$95\.52\./,
		}),
	).toBeVisible();
	const bar = card.getByTestId("paycheck-graph-2026-11-30").getByRole("img");
	const widths = await bar
		.locator("[data-tone]")
		.evaluateAll((nodes) =>
			nodes.map((node) =>
				Number.parseFloat(
					(node as HTMLElement).style.getPropertyValue("--segment-width"),
				),
			),
		);
	expect(widths).toHaveLength(5);
	expect(widths[0]).toBeCloseTo((275.55 / 7449.65) * 100, 6);
	expect(widths[4]).toBeCloseTo((95.52 / 7449.65) * 100, 6);
	expect(await card.getByText("Cycle budget").count()).toBe(0);
	expect(await card.getByText("Next cycle spending").count()).toBe(0);
	await expect(
		card.getByRole("heading", { name: "Bills before the Nov 30 paycheck" }),
	).toBeVisible();
	await expect(
		card.getByRole("img", {
			name: "Payment progress: Paid $175.00. Still to pay $4,054.65.",
		}),
	).toBeVisible();
	await expect(card.getByTestId("paid-this-period")).toHaveText(
		"Paid · $175.00",
	);
	await expect(card.getByTestId("still-to-pay-this-period")).toHaveText(
		"Still to pay · $4,054.65",
	);
	await expect(
		card.getByText("Short by $20.00 before a scheduled payment"),
	).toBeVisible();
	await expect(card.getByTestId("cash-on-hand")).toHaveCount(0);

	const paymentDetails = card
		.locator("summary")
		.filter({ hasText: "Payment details" });
	await expect(card.getByText("Synthetic rent")).toHaveCount(0);
	await paymentDetails.focus();
	await page.keyboard.press("Enter");
	await expect(card.getByText("No bill details")).toBeVisible();
	await expect(card.getByText("Synthetic rent")).toHaveCount(0);
	expect(await card.evaluate((node) => node.scrollWidth)).toBeLessThanOrEqual(
		await card.evaluate((node) => node.clientWidth),
	);
	await card
		.getByRole("button", {
			name: /^(?:Transactions this period|\d+ transactions? this period)$/,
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

test("an unknown paycheck amount stays unknown without hiding payment details", async ({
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
				billsTotal: null,
				left: null,
			},
		],
	});
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(
		card.getByRole("heading", { name: "Nov 30 paycheck", exact: true }),
	).toBeVisible();
	await expect(card.getByTestId("paycheck-amount-2026-11-30")).toHaveText(
		"Unavailable",
	);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"Unavailable",
	);
	await expect(card.getByTestId("paycheck-graph-2026-11-30")).toHaveCount(0);
	await expect(card.getByTestId("spare-cash")).toHaveText("$300.92");
	await expect(
		card.getByRole("img", { name: /^Payment progress: / }),
	).toBeVisible();
	await expect(
		card.getByRole("heading", { name: "Bills before the Nov 30 paycheck" }),
	).toBeVisible();
	await card
		.getByRole("button", { name: "0 transactions this period" })
		.click();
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
			nextPaycheck: "2026-11-30",
			dueBeforeNextPaycheck: null,
			spare: null,
		},
		reasons: ["cash-baseline-missing"],
		paychecks: [
			{
				...novemberPaycheck,
				amount: 7339.65,
				left: -110,
			},
		],
		stillToPayThisPeriod: null,
		forecastCashRoom: -80,
	});
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByTestId("spare-cash")).toHaveText(
		"Cash balance missing",
	);
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"Over by $110.00",
	);
	await expect(card.getByTestId("paycheck-graph-2026-11-30")).toHaveCount(0);
	await expect(card.getByTestId("paid-this-period")).toHaveText("$175.00");
	await expect(card.getByTestId("still-to-pay-this-period")).toHaveText(
		"Unavailable",
	);
	await expect(
		card.getByRole("img", { name: /^Payment progress: / }),
	).toHaveCount(0);
	await expect(
		card.getByText("Short by $80.00 before a scheduled payment"),
	).toBeVisible();
});

test("paycheck budget uses header Save, native validation, and one complete request", async ({
	page,
}) => {
	await overrideSummary(page);
	await page.goto("/outlook");
	const putCount = countSettingsPuts(page);
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByTestId("spare-cash")).toBeVisible();
	await card.getByRole("button", { name: "Configure" }).click();
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const payday = drawer.getByLabel("Card payoff day of month");
	const target = drawer.getByLabel("Savings goal per paycheck ($)");
	const save = drawer.getByRole("button", { name: "Save", exact: true });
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
	await target.fill("500");
	await expect(target).toHaveAttribute("aria-describedby", /unsaved/);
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
		savingsTarget: 500,
	});
	expect(response.request().postDataJSON()).not.toHaveProperty("cycleStartDay");
	expect(putCount()).toBe(1);
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
	await page.keyboard.press("Escape");
	await expect(card.getByTestId("paycheck-graph-2026-11-30")).toBeVisible();
	await expect(card.getByTestId("paycheck-left-2026-11-30")).toHaveText(
		"$95.52",
	);
});

test("mixed configuration changes persist across tabs and save once", async ({
	page,
}) => {
	await overrideSummary(page);
	const putCount = countSettingsPuts(page);
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const target = drawer.getByLabel("Savings goal per paycheck ($)");
	const checking = drawer.getByRole("button", { name: /Everyday checking/ });
	const portfolio = drawer.getByRole("button", {
		name: /Investment portfolio/,
	});
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(target).toHaveValue("0");
	// The automatic cash set must be resolved before toggling, or the first
	// click collapses against an empty set and drops the checking account.
	await expect(checking).toHaveAttribute("aria-pressed", "true");
	await expect(portfolio).toHaveAttribute("aria-pressed", "false");
	await expect(save).toBeDisabled();

	await target.fill("450");
	await portfolio.click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(2);
	await expect(save).toBeEnabled();
	expect(putCount()).toBe(0);

	await portfolio.click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "false");
	await expect(portfolio.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(1);
	await expect(save).toBeEnabled();
	await portfolio.click();

	await drawer.getByRole("tab", { name: /Transactions/ }).click();
	await expect(
		drawer.getByRole("button", { name: "Save", exact: true }),
	).toHaveCount(0);
	await drawer.getByRole("tab", { name: /Configure/ }).click();
	await expect(target).toHaveValue("450");
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(2);
	expect(putCount()).toBe(0);

	await page.keyboard.press("Escape");
	const confirm = page.getByRole("alertdialog", {
		name: "Discard changes?",
	});
	await expect(confirm).toBeVisible();
	await confirm.getByRole("button", { name: "Continue editing" }).click();
	await expect(drawer).toBeVisible();
	await expect(target).toHaveValue("450");

	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	const response = await saved;
	expect(response.ok()).toBe(true);
	const body = response.request().postDataJSON();
	expect(body).toMatchObject({ savingsTarget: 450 });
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
				savingsTarget: 250,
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
		const target = drawer.getByLabel("Savings goal per paycheck ($)");
		const checking = drawer.getByRole("button", { name: /Everyday checking/ });
		const save = drawer.getByRole("button", { name: "Save", exact: true });
		await expect(payday).toBeDisabled();
		await expect(target).toBeDisabled();
		await expect(checking).toBeDisabled();
		await expect(save).toBeDisabled();
		expect(putCount()).toBe(0);

		releaseSettings();
		await expect(payday).toHaveValue("15");
		await expect(target).toHaveValue("250");
		await expect(checking).toHaveAttribute("aria-pressed", "true");
		await expect(target).toBeEnabled();
		await expect(save).toBeDisabled();

		await target.fill("300");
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
			cardPayoffDay: 15,
			savingsTarget: 300,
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
	const target = drawer.getByLabel("Savings goal per paycheck ($)");
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(target).toHaveValue("0");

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

	await target.fill("321");
	await expect(save).toBeEnabled();
	const failed = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	expect((await failed).status()).toBe(500);

	await expect(drawer).toBeVisible();
	await expect(target).toHaveValue("321");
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
		savingsTarget: 321,
	});
	await expect(drawer.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
});

test("pending save status stays visible after switching tabs", async ({
	page,
}) => {
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const target = drawer.getByLabel("Savings goal per paycheck ($)");
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	const close = drawer.getByRole("button", { name: "Close", exact: true });
	await target.fill("222");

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

		await drawer.getByRole("tab", { name: /Transactions/ }).click();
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
