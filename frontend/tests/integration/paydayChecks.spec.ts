import { expect, request, test, type Page } from "./base.ts";
import { FIXTURE_API } from "./fixture.ts";

// Summary refetches can outlive the final assertion. Drain their route
// handlers before Playwright disposes the page's API request context.
test.afterEach(async ({ page }) => {
	await page.unrouteAll({ behavior: "wait" });
});

const headline = {
	cashAsOf: "2026-11-17",
	status: "available",
	reasons: [],
	checkingAvailable: 300.92,
	bills: [
		{
			id: "rent",
			date: "2026-11-25",
			actualDate: null,
			status: "pending",
			name: "Synthetic rent",
			amount: 175,
		},
	],
	statements: [
		{
			accountId: "card",
			name: "Synthetic card",
			closingDate: "2026-11-19",
			kind: "estimated",
			amount: 2890.56,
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
			json: { ...body, ...headline, ...patch },
		});
	});
}

async function setSelectedAccounts(spendingAccountIds: string[]) {
	const api = await request.newContext();
	try {
		const response = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
			data: {
				accountIds: null,
				spendingAccountIds,
				incomeScheduleIds: [],
				transactionIds: null,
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

test("the near-term card reports observed cash without cycle or forecast machinery", async ({
	page,
}) => {
	await page.setViewportSize({ width: 360, height: 800 });
	await overrideSummary(page);
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(
		card.getByRole("region", { name: "Cash evidence" }),
	).toBeVisible();
	await expect(card.getByRole("status")).toHaveText("Cash evidence available");
	await expect(card.getByTestId("cash-on-hand")).toHaveText("$300.92");
	await expect(card.getByText("As of Nov 17")).toBeVisible();
	for (const text of [
		"Cycle budget",
		"Next cycle spending",
		"Payment progress",
		"paycheck",
		"Resets in",
		"Short by",
	])
		await expect(card.getByText(text, { exact: false })).toHaveCount(0);

	await card
		.getByRole("button", {
			name: /^(?:Transactions|\d+ transactions?)$/,
		})
		.click();
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	await expect(
		drawer.getByRole("heading", { name: "Spending", exact: true }),
	).toBeVisible();
	await expect(
		drawer.getByRole("heading", { name: "Bills and payments" }),
	).toBeVisible();
	await expect(
		drawer.getByRole("heading", { name: "Card statements" }),
	).toBeVisible();
	expect(await card.evaluate((node) => node.scrollWidth)).toBeLessThanOrEqual(
		await card.evaluate((node) => node.clientWidth),
	);
});

test("unknown cash stays unknown while the status and transaction action stay usable", async ({
	page,
}) => {
	await overrideSummary(page, {
		status: "uncertain",
		checkingAvailable: null,
		reasons: ["cash-baseline-missing", "made-up-code"],
	});
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.getByTestId("cash-on-hand")).toHaveText(
		"Cash balance missing",
	);
	await expect(card.getByRole("status")).toHaveText("Cash evidence incomplete");
	await expect(
		card.getByText("A selected account has no cash observation."),
	).toBeVisible();
	await expect(
		card.getByText("Some cash evidence is incomplete."),
	).toBeVisible();
	await expect(card.getByText("made-up-code")).toHaveCount(0);
	await expect(
		card.getByRole("button", {
			name: /^(?:Transactions|\d+ transactions?)$/,
		}),
	).toBeVisible();
});

test("configure saves only the selected accounts and keeps the draft across tabs", async ({
	page,
}) => {
	await overrideSummary(page);
	const putCount = countSettingsPuts(page);
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const checking = drawer.getByRole("button", {
		name: /Everyday checking/,
	});
	const portfolio = drawer.getByRole("button", {
		name: /Investment portfolio/,
	});
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(drawer.getByText("Cycle start day")).toHaveCount(0);
	await expect(drawer.getByText("Payday of month")).toHaveCount(0);
	await expect(drawer.getByText("Monthly savings goal ($)")).toHaveCount(0);
	await expect(save).toBeDisabled();

	await portfolio.click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(portfolio.getByText("Unsaved", { exact: true })).toBeVisible();
	await expect(save).toBeEnabled();
	expect(putCount()).toBe(0);

	await drawer.getByRole("tab", { name: /Transactions/ }).click();
	await expect(
		drawer.getByRole("button", { name: "Save", exact: true }),
	).toHaveCount(0);
	await drawer.getByRole("tab", { name: /Configure/ }).click();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(checking).toHaveAttribute("aria-pressed", "true");

	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	const response = await saved;
	expect(response.ok()).toBe(true);
	expect(response.request().postDataJSON().spendingAccountIds).toHaveLength(2);
	expect(putCount()).toBe(1);
	await expect(save).toBeDisabled();
});

test("URL-restored Configure waits for saved settings before enabling edits", async ({
	page,
}) => {
	await overrideSummary(page);
	await setSelectedAccounts(["checking"]);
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
		const checking = drawer.getByRole("button", { name: /Everyday checking/ });
		const portfolio = drawer.getByRole("button", {
			name: /Investment portfolio/,
		});
		const save = drawer.getByRole("button", { name: "Save", exact: true });
		await expect(checking).toBeDisabled();
		await expect(portfolio).toBeDisabled();
		await expect(save).toBeDisabled();
		expect(putCount()).toBe(0);

		releaseSettings();
		await expect(checking).toHaveAttribute("aria-pressed", "true");
		await expect(portfolio).toHaveAttribute("aria-pressed", "false");
		await expect(portfolio).toBeEnabled();

		await portfolio.click();
		await expect(save).toBeEnabled();
		const saved = page.waitForResponse(
			(response) =>
				new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
				response.request().method() === "PUT",
		);
		await save.click();
		expect((await saved).ok()).toBe(true);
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
	const portfolio = drawer.getByRole("button", {
		name: /Investment portfolio/,
	});
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	await expect(portfolio).toHaveAttribute("aria-pressed", "false");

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

	await portfolio.click();
	await expect(save).toBeEnabled();
	const failed = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	expect((await failed).status()).toBe(500);

	await expect(drawer).toBeVisible();
	await expect(portfolio).toHaveAttribute("aria-pressed", "true");
	await expect(portfolio.getByText("Unsaved", { exact: true })).toBeVisible();
	await expect(
		drawer.getByText(
			"Changes were not saved. Review the values and try again.",
		),
	).toBeVisible();
	await expect(save).toBeEnabled();

	const retried = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
			response.request().method() === "PUT",
	);
	await save.click();
	expect((await retried).ok()).toBe(true);
	await expect(portfolio.getByText("Unsaved", { exact: true })).toHaveCount(0);
	await expect(save).toBeDisabled();
});

test("pending save status stays visible after switching tabs", async ({
	page,
}) => {
	await page.goto("/outlook?detail=safe-spending&tab=configure");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	const portfolio = drawer.getByRole("button", {
		name: /Investment portfolio/,
	});
	const save = drawer.getByRole("button", { name: "Save", exact: true });
	const close = drawer.getByRole("button", { name: "Close", exact: true });
	await portfolio.click();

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

		releasePut();
		expect((await saved).ok()).toBe(true);
		await expect(drawer.getByText("Saving changes…")).toHaveCount(0);
		await expect(close).toBeEnabled();
	} finally {
		releasePut();
	}
});
