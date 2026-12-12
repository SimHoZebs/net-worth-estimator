import { expect, request, test, type Locator, type Page } from "./base.ts";
import {
	FIXTURE_API,
	readSavedServerModel,
	stampFixtureOnboarding,
} from "./fixture.ts";

// Behavioural journeys for the transaction detail sheet and the safe-spending
// sheets: focus and Escape handling, save round-trips, dirty guards, and the
// occurrence-claim flow. Pixel-exact shell geometry is covered by unit tests.
async function appendModelRows(
	key: "transactions" | "schedules",
	rows: Record<string, unknown>[],
): Promise<void> {
	const api = await request.newContext();
	try {
		const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
		if (!read.ok()) throw new Error(`model read failed: ${read.status()}`);
		const { model } = (await read.json()) as {
			model: Record<string, unknown[]> & Record<string, unknown>;
		};
		const response = await api.post(`${FIXTURE_API}/v1/model/import`, {
			data: { model: { ...model, [key]: [...(model[key] ?? []), ...rows] } },
		});
		if (!response.ok())
			throw new Error(
				`model import failed: ${response.status()} ${await response.text()}`,
			);
		const body = (await response.json()) as {
			saved: boolean;
			issues: unknown[];
		};
		expect(body.saved).toBe(true);
		expect(body.issues).toEqual([]);
	} finally {
		await api.dispose();
	}
}

function appendModelTransactions(transactions: Record<string, unknown>[]) {
	return appendModelRows("transactions", transactions);
}

function appendModelSchedules(schedules: Record<string, unknown>[]) {
	return appendModelRows("schedules", schedules);
}

async function seedCardCharge(): Promise<void> {
	const noon = new Date();
	noon.setHours(12, 0, 0, 0);
	const postedTime = Math.floor(noon.getTime() / 1000);
	await appendModelTransactions([
		{
			id: "01900000-0000-7000-8000-000000000099",
			name: "Sheet parity charge",
			sourceAccountId: "checking",
			destinations: [],
			amount: {
				resolver: "expression",
				config: { expression: "100" },
				inputs: {},
			},
			postedTime,
			transactionTime: postedTime,
			enabled: true,
		},
	]);
}

async function openTransactionDetail(page: Page) {
	// Any transaction row opens the same detail shell; the transactions
	// page always lists the baseline rows.
	await page.goto("/transactions");
	const row = page.getByRole("button", { name: /^View / }).first();
	await row.click();
	const sheet = page.locator('[data-slot="sheet-content"]').first();
	await expect(sheet).toBeVisible();
	return { sheet, row };
}

async function openNamedTransactionDetail(page: Page, name: string) {
	await page.goto("/transactions");
	const row = page.getByRole("button", {
		name: new RegExp(`^View ${name} `),
	});
	await expect(row).toBeVisible();
	await row.click();
	const sheet = page.locator('[data-slot="sheet-content"]').first();
	await expect(sheet).toBeVisible();
	return sheet;
}

function expectNoPostedBadge(sheet: Locator): Promise<void> {
	return expect(
		sheet.locator('[data-slot="badge"]').filter({ hasText: /^Posted$/ }),
	).toHaveCount(0);
}

// The header exposes exactly one visible, editable Name field. The dialog's
// semantic title is deliberately hidden and stable, so only this input may be
// used to measure header geometry.
function detailNameInput(sheet: Locator): Locator {
	return sheet.getByRole("textbox", { name: "Name", exact: true });
}

// Group headers carry the date (a <time> element); data rows carry none.
const INLINE_DATE = /^[A-Z][a-z]{2} \d{1,2}, \d{4}$/;

async function firstTransactionRow(page: Page): Promise<Locator> {
	await page.goto("/transactions");
	const button = page.getByRole("button", { name: /^View / }).first();
	await expect(button).toBeVisible();
	return page.getByRole("row").filter({ has: button }).first();
}

// The open action intentionally overlays cell text, so a locator click aimed at
// the text is intercepted by the stretched hit area. Dispatch the same real
// mouse click at the text's centre and let the hit area decide the target.
async function clickText(page: Page, text: Locator): Promise<void> {
	await text.scrollIntoViewIfNeeded();
	const box = await text.boundingBox();
	if (!box) throw new Error("text is not visible");
	await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
}

async function expectNoHorizontalOverflow(page: Page): Promise<void> {
	// A layout that relies on clipped overflow would pass a visibility check
	// but still widen its scroll container, so measure the containers too.
	const geometry = await page.evaluate(() => {
		const table = document.querySelector('[data-slot="table-container"]');
		const sheetBody = document.querySelector('[data-slot="sheet-body"]');
		return {
			page: document.documentElement.scrollWidth - window.innerWidth,
			table: table ? table.scrollWidth - table.clientWidth : 0,
			sheet: sheetBody ? sheetBody.scrollWidth - sheetBody.clientWidth : 0,
		};
	});
	expect(geometry.page).toBeLessThanOrEqual(1);
	expect(geometry.table).toBeLessThanOrEqual(1);
	expect(geometry.sheet).toBeLessThanOrEqual(1);
}

test("clean Escape closes the sheet and returns focus to the row", async ({
	page,
}) => {
	const { sheet, row } = await openTransactionDetail(page);
	await expect(detailNameInput(sheet)).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(sheet).not.toBeVisible();
	await expect(row).toBeFocused();
});

test("opening transaction detail does not focus or select the header Name", async ({
	page,
}) => {
	const { sheet, row } = await openTransactionDetail(page);
	const name = detailNameInput(sheet);
	await expect(name).toBeVisible();
	// Focus lands on the sheet container itself, not the Name input, so
	// opening with the mouse neither focuses the title field nor selects
	// its text (Base UI's touch default already behaves this way).
	await expect(sheet).toBeFocused();
	await expect(name).not.toBeFocused();
	const state = await name.evaluate((el) => {
		const input = el as HTMLInputElement;
		return {
			start: input.selectionStart,
			end: input.selectionEnd,
			value: input.value,
			active: document.activeElement === input,
		};
	});
	expect(state.value.length).toBeGreaterThan(0);
	expect(state.active).toBe(false);
	expect(state.start === 0 && state.end === state.value.length).toBe(false);
	// Tab from the container reaches the first control normally, and a
	// clean Escape still closes the sheet back to the row.
	await page.keyboard.press("Tab");
	await expect(name).toBeFocused();
	await page.keyboard.press("Escape");
	await expect(sheet).not.toBeVisible();
	await expect(row).toBeFocused();
});

test("clicking name or amount text opens the transaction; keyboard activation works", async ({
	page,
}) => {
	const sheet = () => page.locator('[data-slot="sheet-content"]').first();

	// Click the transaction name text.
	let row = await firstTransactionRow(page);
	await clickText(page, row.locator("th strong"));
	await expect(sheet()).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(sheet()).not.toBeVisible();

	// Click the group header date: headers carry no action, so nothing opens.
	const header = page.locator('[data-slot="table-body"] tr').first();
	await expect(header.getByText(INLINE_DATE)).toBeVisible();
	await expect(header.getByRole("button")).toHaveCount(0);

	// Click the amount text.
	row = await firstTransactionRow(page);
	await clickText(page, row.locator("td").last().locator("strong").first());
	await expect(sheet()).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(sheet()).not.toBeVisible();

	// The row header holds the single open action and no extra cell was added.
	row = await firstTransactionRow(page);
	await expect(row.locator("th button")).toHaveCount(1);
	await expect(row.locator("td button")).toHaveCount(0);
	await expect(row.locator("td, th")).toHaveCount(2);

	// Keyboard activation on the one accessible button still opens it.
	const open = row.getByRole("button", { name: /^View / });
	await open.focus();
	await page.keyboard.press("Enter");
	await expect(sheet()).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(sheet()).not.toBeVisible();

	// On mobile the same header button covers the row, so text clicks
	// still open the transaction with no date column at any width.
	await page.setViewportSize({ width: 390, height: 844 });
	row = await firstTransactionRow(page);
	await clickText(page, row.locator("th strong"));
	await expect(sheet()).toBeVisible();
});

test("a long transaction title ellipsizes at narrow width without overflow", async ({
	page,
}) => {
	const title =
		"Long mobile transaction title that must use the full available column width at narrow mobile sizes";
	const noon = new Date();
	noon.setHours(12, 0, 0, 0);
	const postedTime = Math.floor(noon.getTime() / 1000);
	await appendModelTransactions([
		{
			id: "01900000-0000-7000-8000-000000000098",
			name: title,
			sourceAccountId: "checking",
			destinations: [],
			amount: {
				resolver: "expression",
				config: { expression: "5" },
				inputs: {},
			},
			postedTime,
			transactionTime: postedTime,
			enabled: true,
		},
	]);
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto("/transactions");
	await page.getByRole("textbox", { name: "Search transactions" }).fill(title);
	const button = page.getByRole("button", {
		name: new RegExp(`^View ${title} `),
	});
	const row = page.getByRole("row").filter({ has: button }).first();
	await expect(row).toBeVisible();
	const geometry = await row.evaluate((el) => {
		const titleEl = el.querySelector("th strong") as HTMLElement;
		return {
			scrollWidth: titleEl.scrollWidth,
			clientWidth: titleEl.clientWidth,
			textOverflow: getComputedStyle(titleEl).textOverflow,
		};
	});
	expect(geometry.scrollWidth).toBeGreaterThan(geometry.clientWidth);
	expect(geometry.textOverflow).toBe("ellipsis");
	await expectNoHorizontalOverflow(page);
});

test("header Name edits save and survive a reopen", async ({ page }) => {
	await seedCardCharge();
	const sheet = await openNamedTransactionDetail(page, "Sheet parity charge");
	const name = detailNameInput(sheet);
	await expect(name).toHaveValue("Sheet parity charge");
	await name.fill("Renamed sheet charge");
	const save = sheet.getByRole("button", { name: "Save changes" });
	await expect(save).toBeEnabled();
	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname ===
				"/v1/transactions/01900000-0000-7000-8000-000000000099/amend" &&
			response.request().method() === "POST" &&
			response.ok(),
	);
	await save.click();
	expect((await saved).ok()).toBe(true);
	await expect(sheet).not.toBeVisible();
	const renamed = page.getByRole("button", {
		name: /^View Renamed sheet charge /,
	});
	await expect(renamed).toBeVisible();
	await renamed.click();
	const reopened = page.locator('[data-slot="sheet-content"]').first();
	await expect(detailNameInput(reopened)).toHaveValue("Renamed sheet charge");
});

test("header Name dirty edits are guarded by Cancel", async ({ page }) => {
	const { sheet } = await openTransactionDetail(page);
	const name = detailNameInput(sheet);
	await name.fill("Guarded header change");
	const cancel = sheet.getByRole("button", { name: "Cancel", exact: true });
	await cancel.click();
	const confirm = page.getByRole("alertdialog", {
		name: "Discard unsaved changes?",
	});
	await expect(confirm).toBeVisible();
	await confirm.getByRole("button", { name: "Continue editing" }).click();
	await expect(name).toHaveValue("Guarded header change");
	await cancel.click();
	await confirm.getByRole("button", { name: "Discard changes" }).click();
	await expect(sheet).not.toBeVisible();
});

test("Amount shows a positive value", async ({ page }) => {
	const { sheet } = await openTransactionDetail(page);
	const amount = sheet.getByRole("spinbutton", { name: "Amount", exact: true });
	await expect(amount).toBeVisible();
	expect(Number(await amount.inputValue())).toBeGreaterThan(0);
});

test("posted date is shown without a status row or Posted badge when it matches occurred", async ({
	page,
}) => {
	await seedCardCharge();
	const sheet = await openNamedTransactionDetail(page, "Sheet parity charge");
	const rows = sheet.locator("[data-detail-row]");
	await expect(rows.filter({ hasText: "Posted" })).toBeVisible();
	await expect(rows.filter({ hasText: "Status" })).toHaveCount(0);
	await expectNoPostedBadge(sheet);
});

test("both writable date rows have distinct accessible names", async ({
	page,
}) => {
	const { sheet } = await openTransactionDetail(page);
	const rows = sheet.locator("[data-detail-row]");
	const occurred = rows.filter({ hasText: "Occurred" });
	const posted = rows.filter({ hasText: "Posted" });
	const occurredButton = occurred.getByRole("button");
	const postedButton = posted.getByRole("button");
	await expect(occurredButton).toBeVisible();
	await expect(postedButton).toBeVisible();
	await occurredButton.press("Enter");
	const dialog = page.getByRole("dialog", { name: "Transaction dates" });
	await expect(dialog).toBeVisible();
	await dialog.getByLabel("Occurred").fill("2026-11-20");
	await dialog.getByRole("button", { name: "Apply" }).click();
	await expect(occurred).toContainText("Nov 20, 2026");
	await postedButton.press("Enter");
	await expect(dialog).toBeVisible();
	await dialog.getByLabel("Posted").fill("2026-11-20");
	await dialog.getByRole("button", { name: "Apply" }).click();
	await expect(posted).toContainText("Nov 20, 2026");
	// Equal values still name the two triggers by their visible row labels.
	await expect(occurredButton).toHaveAccessibleName(
		/^Occurred .*Nov 20, 2026$/,
	);
	await expect(postedButton).toHaveAccessibleName(/^Posted .*Nov 20, 2026$/);
});

test.describe("read-only dates", () => {
	test.use({ fixtureOptions: { readOnly: true } });

	test("header Name and Amount stay read-only", async ({ page }) => {
		const { sheet } = await openTransactionDetail(page);
		const name = detailNameInput(sheet);
		const amount = sheet.getByRole("spinbutton", {
			name: "Amount",
			exact: true,
		});
		for (const input of [name, amount]) {
			expect(
				await input.evaluate((el) => (el as HTMLInputElement).readOnly),
			).toBe(true);
		}
		await expect(
			sheet.getByRole("button", { name: "Save changes" }),
		).toBeDisabled();
		await expect(name).toHaveAccessibleName("Name");
	});

	test("stay static and noninteractive", async ({ page }) => {
		const { sheet } = await openTransactionDetail(page);
		const rows = sheet.locator("[data-detail-row]");
		await expect(
			rows.filter({ hasText: "Occurred" }).getByRole("button"),
		).toHaveCount(0);
		await expect(
			rows.filter({ hasText: "Posted" }).getByRole("button"),
		).toHaveCount(0);
	});
});

test("standalone transactions have no occurrence chooser", async ({ page }) => {
	await seedCardCharge();
	const sheet = await openNamedTransactionDetail(page, "Sheet parity charge");
	const rows = sheet.locator("[data-detail-row]");
	await expect(
		rows.filter({ hasText: "Records an occurrence of" }),
	).toBeVisible();
	await expect(rows.filter({ hasText: "Replaces occurrence on" })).toHaveCount(
		0,
	);
});

const claimStamp = Math.floor(Date.now() / 1000);

test.describe("occurrence chooser follows the schedule link", () => {
	test.use({
		fixtureOptions: {
			bankTransactions: [
				{
					id: "claim-pending-hold",
					description: "Claim pending hold",
					amount: "-40.00",
					posted: claimStamp,
					pending: true,
				},
			],
		},
	});

	async function seedClaimSchedule(today: string) {
		await appendModelSchedules([
			{
				id: "claim-test-schedule",
				name: "Claim test schedule",
				sourceAccountId: "checking",
				destinations: null,
				amount: {
					resolver: "expression",
					config: { expression: "40" },
					inputs: {},
				},
				recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
				startDate: today,
				endDate: null,
				annualCap: null,
				priority: 1,
				enabled: true,
			},
		]);
	}

	function todayLabel(today: string) {
		return new Date(`${today}T00:00:00Z`).toLocaleDateString("en-US", {
			month: "short",
			day: "numeric",
			year: "numeric",
			timeZone: "UTC",
		});
	}

	test("selecting a schedule reveals the chooser and clearing it drops the stale date", async ({
		page,
	}) => {
		const today = new Date().toISOString().slice(0, 10);
		await seedClaimSchedule(today);
		const sheet = await openNamedTransactionDetail(page, "Claim pending hold");
		const rows = sheet.locator("[data-detail-row]");
		const scheduleRow = rows.filter({ hasText: "Records an occurrence of" });
		const occurrenceRow = rows.filter({ hasText: "Replaces occurrence on" });
		await expect(scheduleRow.getByRole("combobox")).toBeVisible();
		await expect(occurrenceRow).toHaveCount(0);

		await scheduleRow.getByRole("combobox").click();
		await page.getByRole("option", { name: "Claim test schedule" }).click();
		await expect(occurrenceRow).toBeVisible();

		await occurrenceRow.getByRole("combobox").click();
		await page
			.getByRole("option")
			.filter({ hasText: INLINE_DATE })
			.first()
			.click();
		const chosenDateLabel = todayLabel(today);
		await expect(occurrenceRow.getByRole("combobox")).toContainText(
			chosenDateLabel,
		);
		// The link is shown once, by the claim fields themselves. There is no
		// second linked-occurrence capsule or direct Remove action in the body.
		await expect(
			sheet.getByText(/Replaces Claim test schedule occurrence on/),
		).toHaveCount(0);
		await expect(
			sheet.getByText("Claim test schedule", { exact: true }),
		).toHaveCount(1);
		await expect(
			sheet.getByRole("button", { name: /^Remove occurrence recorded by/ }),
		).toHaveCount(0);
		await expect(
			sheet.getByRole("button", { name: "Save changes" }),
		).toBeEnabled();

		await scheduleRow.getByRole("combobox").click();
		await page.getByRole("option", { name: "Standalone record" }).click();
		await expect(occurrenceRow).toHaveCount(0);

		await scheduleRow.getByRole("combobox").click();
		await page.getByRole("option", { name: "Claim test schedule" }).click();
		await expect(occurrenceRow).toBeVisible();
		await expect(occurrenceRow.getByRole("combobox")).toContainText(
			/Choose the occurrence|No claimable occurrences/,
		);
		await expectNoHorizontalOverflow(page);
	});

	test("a saved link shows once in the fields and unlink saving keeps the row", async ({
		page,
	}) => {
		const today = new Date().toISOString().slice(0, 10);
		await seedClaimSchedule(today);
		const noon = new Date();
		noon.setHours(12, 0, 0, 0);
		const posted = Math.floor(noon.getTime() / 1000);
		await appendModelTransactions([
			{
				id: "01900000-0000-7000-8000-0000000000c2",
				name: "Linked sheet charge",
				sourceAccountId: "checking",
				destinations: [],
				amount: {
					resolver: "expression",
					config: { expression: "40" },
					inputs: {},
				},
				postedTime: posted,
				transactionTime: posted,
				enabled: true,
				claim: { scheduleId: "claim-test-schedule", occurrenceDate: today },
			},
		]);
		const sheet = await openNamedTransactionDetail(page, "Linked sheet charge");
		const rows = sheet.locator("[data-detail-row]");
		await expect(
			rows.filter({ hasText: "Replaces occurrence on" }),
		).toBeVisible();
		// The link appears once, in the claim fields, with no second summary
		// or direct Remove action.
		await expect(
			sheet.getByText(/Replaces Claim test schedule occurrence on/),
		).toHaveCount(0);
		await expect(
			sheet.getByText("Claim test schedule", { exact: true }),
		).toHaveCount(1);
		await expect(
			sheet.getByRole("button", { name: /^Remove occurrence recorded by/ }),
		).toHaveCount(0);

		await rows
			.filter({ hasText: "Records an occurrence of" })
			.getByRole("combobox")
			.click();
		await page.getByRole("option", { name: "Standalone record" }).click();
		await expect(
			rows.filter({ hasText: "Replaces occurrence on" }),
		).toHaveCount(0);
		const save = sheet.getByRole("button", { name: "Save changes" });
		await expect(save).toBeEnabled();
		await save.click();
		await expect(sheet).not.toBeVisible();

		const model = await readSavedServerModel();
		const linked = model.transactions.find(
			(row) => row.name === "Linked sheet charge",
		);
		expect(linked).toBeDefined();
		expect(linked!.claim ?? null).toBeNull();
	});
});

test.describe("exception indicators without a status row", () => {
	test.use({
		fixtureOptions: {
			bankTransactions: [
				{
					id: "detail-pending-hold",
					description: "Detail pending hold",
					amount: "-30.00",
					posted: 1795712400,
					pending: true,
				},
			],
		},
	});
	test("applying a posted date updates the pending row before save and persists", async ({
		page,
	}) => {
		const sheet = await openNamedTransactionDetail(page, "Detail pending hold");
		const posted = sheet
			.locator("[data-detail-row]")
			.filter({ hasText: "Posted" });
		await expect(posted.locator("span").last()).toHaveText("Not yet posted");
		await posted.getByRole("button").press("Enter");
		const dialog = page.getByRole("dialog", { name: "Transaction dates" });
		await expect(dialog).toBeVisible();
		await dialog.getByLabel("Posted").fill("2026-11-27");
		await dialog.getByRole("button", { name: "Apply" }).click();
		await expect(posted.locator("span").last()).toHaveText("Nov 27, 2026");

		const save = sheet.getByRole("button", { name: "Save changes" });
		await expect(save).toBeEnabled();
		await save.click();
		await expect(sheet).not.toBeVisible();

		const reopened = await openNamedTransactionDetail(
			page,
			"Detail pending hold",
		);
		const reopenedPosted = reopened
			.locator("[data-detail-row]")
			.filter({ hasText: "Posted" });
		await expect(reopenedPosted.locator("span").last()).toHaveText(
			"Nov 27, 2026",
		);
		await expect(
			reopened.locator('[data-slot="badge"]').filter({ hasText: "Pending" }),
		).toHaveCount(0);
	});
});

test("nested sharing sheet shares the canonical shell with Escape stack", async ({
	page,
}) => {
	const { sheet } = await openTransactionDetail(page);
	const sharing = sheet.getByRole("button", {
		name: /Open sharing settings/,
	});
	await sharing.click();
	const nested = page.locator('[data-slot="sheet-content"]', {
		has: page.locator('[data-slot="sheet-title"]', { hasText: "Sharing" }),
	});
	await expect(nested).toBeVisible();
	// Escape closes only the nested sheet; the parent stays open and focus
	// returns to the sharing button.
	await page.keyboard.press("Escape");
	await expect(nested).toHaveCount(0);
	await expect(sheet).toBeVisible();
	await expect(sharing).toBeFocused();
});

test("safe spending sheets stack with Escape", async ({ page }) => {
	await page.setViewportSize({ width: 1280, height: 480 });
	await seedCardCharge();
	const api = await request.newContext();
	try {
		const settings = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
			data: {
				cardPayoffDay: 30,
				cardAccountIds: null,
				cashAccountIds: ["checking"],
				incomeScheduleIds: ["salary"],
				billScheduleIds: null,
			},
		});
		expect(settings.ok(), await settings.text()).toBe(true);
	} finally {
		await api.dispose();
	}
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.locator('[aria-busy="true"]')).toHaveCount(0);
	await card.getByRole("button", { name: "Configure", exact: true }).click();
	const configure = page.locator('[data-slot="sheet-content"]').first();
	await expect(configure).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(configure).not.toBeVisible();
	await card
		.getByRole("button", {
			name: /^Details(?:\s+\d+)?$/,
		})
		.click();
	const drawer = page.locator('[data-slot="sheet-content"]').first();
	await expect(drawer).toBeVisible();
	await expect(
		drawer.getByRole("heading", { name: "Spending on open statements" }),
	).toBeVisible();
	const charge = drawer.getByRole("button", {
		name: /^View Sheet parity charge /,
	});
	await charge.click();
	const sheets = page.locator('[data-slot="sheet-content"]');
	await expect(sheets).toHaveCount(2);
	const nestedDetail = sheets.nth(1);
	await expect(nestedDetail).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(nestedDetail).not.toBeVisible();
	await expect(drawer).toBeVisible();
	await expect(charge).toBeFocused();
	await page.keyboard.press("Escape");
	await expect(drawer).not.toBeVisible();
});

test("safe spending keeps the transaction sort for the page session", async ({
	page,
}) => {
	await seedCardCharge();
	await page.goto("/outlook");
	const card = page.getByRole("region", { name: "Safe spending" });
	await expect(card.locator('[aria-busy="true"]')).toHaveCount(0);
	await card
		.getByRole("button", {
			name: /^Details(?:\s+\d+)?$/,
		})
		.click();
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	await drawer
		.getByRole("button", { name: /^Sort transactions: Newest first/ })
		.click();
	await expect(
		drawer.getByRole("button", { name: /^Sort transactions: Oldest first/ }),
	).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(drawer).toBeHidden();

	await card
		.getByRole("button", {
			name: /^Details(?:\s+\d+)?$/,
		})
		.click();
	await expect(
		page
			.getByRole("dialog", { name: "Safe spending" })
			.getByRole("button", { name: /^Sort transactions: Oldest first/ }),
	).toBeVisible();
});

// Regression: long transaction titles (and a spaceless card name) sized the
// sheet's grid tracks to their full nowrap min-content, so the Safe Spending
// sheet scrolled sideways instead of ellipsizing. The Details activity
// tables fit because their scroll container is a direct grid item; the
// Spending tab's merchant rows and drill-down nested theirs inside
// visible-overflow grid items, and the token card name blew out the
// breakdown and per-card rows the same way.
test("safe spending long titles ellipsize without sideways scrolling", async ({
	page,
}) => {
	const spacedTitle =
		"Long mobile transaction title that must use the full available column width at narrow mobile sizes";
	const tokenTitle =
		"VERYLONGTOKENWITHOUTSPACES1234567890ABCDEFGHIJKLMNOPQRSTUVWXYZ";
	const cashTitle =
		"Long cash payment title that also must ellipsize at narrow mobile widths in the cash payments section";
	const tokenCardName =
		"VeryLongCardAccountNameTokenWithoutSpacesForOverflow1234567890ABCDEF";
	const expression = (value: number) => ({
		resolver: "expression",
		config: { expression: String(value) },
		inputs: {},
	});
	const api = await request.newContext();
	try {
		const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
			data: { bankTransactions: [] },
		});
		expect(reset.ok(), await reset.text()).toBe(true);
		await stampFixtureOnboarding(api);
		const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
		expect(read.ok()).toBe(true);
		const { model: baseline } = await read.json();
		const mkAccount = (
			id: string,
			name: string,
			kind: string,
			closing: number | null,
		) => ({
			id,
			name,
			kind,
			enabled: true,
			minBalance: kind === "cash" ? 0 : null,
			maxBalance: kind === "debt" ? 0 : null,
			statementClosingDay: closing,
			statementClosingDaySource: closing ? "owner" : null,
			kindSource: null,
			color: "#2f6f4f",
			display: {
				name,
				components: [{ accountId: id, role: "primary" }],
				interestScheduleId: "",
				paymentScheduleId: "",
			},
		});
		// Anchor to earlier today (UTC): backend activity windows compare
		// UTC days, so the seed must land on today's UTC day (inside both
		// the cash window and the open-statement window), while the
		// settings guard rejects future-dated balance checkpoints — cap
		// at now so runs in the first hour after UTC midnight still work.
		const nowMs = Date.now();
		const utcMidnight = Math.floor(nowMs / 86_400_000) * 86_400_000;
		const posted = Math.floor(Math.min(nowMs, utcMidnight + 3_600_000) / 1000);
		const charge = (
			id: string,
			name: string,
			source: string,
			destinations: string[],
			value: number,
		) => ({
			id,
			name,
			sourceAccountId: source,
			destinations,
			amount: expression(value),
			transactionTime: posted,
			postedTime: posted,
			enabled: true,
		});
		const imported = await api.post(`${FIXTURE_API}/v1/model/import`, {
			data: {
				model: {
					...baseline,
					accounts: [
						...baseline.accounts,
						mkAccount("overflow-card", tokenCardName, "credit_card", 19),
						mkAccount("overflow-cash", "Overflow checking", "cash", null),
					],
					checkpoints: [
						...baseline.checkpoints,
						{
							AccountId: "overflow-card",
							Balance: -180,
							source: "user",
							observedAt: posted - 3600,
						},
						{
							AccountId: "overflow-cash",
							Balance: 1000,
							source: "user",
							observedAt: posted - 3600,
						},
					],
					transactions: [
						...baseline.transactions,
						charge(
							"01900000-0000-7000-8000-000000000097",
							spacedTitle,
							"overflow-card",
							[],
							100,
						),
						charge(
							"01900000-0000-7000-8000-000000000096",
							tokenTitle,
							"overflow-card",
							[],
							80,
						),
						charge(
							"01900000-0000-7000-8000-000000000095",
							cashTitle,
							"overflow-cash",
							["overflow-card"],
							80,
						),
					],
				},
			},
		});
		expect(imported.ok(), await imported.text()).toBe(true);
		const settings = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
			data: {
				cardAccountIds: ["overflow-card"],
				cashAccountIds: ["overflow-cash"],
				incomeScheduleIds: ["salary"],
				billScheduleIds: null,
			},
		});
		expect(settings.ok(), await settings.text()).toBe(true);
	} finally {
		await api.dispose();
	}

	await page.goto("/outlook?detail=safe-spending&tab=details");
	const drawer = page.getByRole("dialog", { name: "Safe spending" });
	await expect(
		drawer.getByRole("heading", { name: "Spending on open statements" }),
	).toBeVisible();
	const rowButton = (title: string) =>
		drawer.getByRole("button", { name: new RegExp(`^View ${title} `) });
	await expect(rowButton(spacedTitle)).toBeVisible();
	// The token card name must actually render (per-card row and the
	// breakdown due-item label), so those hunks are pinned by a visible
	// token name rather than by the seed alone.
	await expect(drawer.getByText(tokenCardName).first()).toBeVisible();

	async function expectSheetFits(): Promise<void> {
		// The tab strip is a deliberate scroll region at 320px; the panel,
		// sheet body, and every table container inside the drawer are not.
		const geometry = await drawer.evaluate((root) => {
			const overflowOf = (el: Element) => {
				const node = el as HTMLElement;
				return node.scrollWidth - node.clientWidth;
			};
			const panel = root.querySelector('[data-slot="tabs-content"]');
			const body = root.querySelector('[data-slot="sheet-body"]');
			return {
				document: document.documentElement.scrollWidth - window.innerWidth,
				panel: panel ? overflowOf(panel) : 0,
				body: body ? overflowOf(body) : 0,
				tables: [...root.querySelectorAll('[data-slot="table-container"]')].map(
					overflowOf,
				),
			};
		});
		expect(geometry.document).toBeLessThanOrEqual(1);
		expect(geometry.panel).toBeLessThanOrEqual(1);
		expect(geometry.body).toBeLessThanOrEqual(1);
		for (const table of geometry.tables) expect(table).toBeLessThanOrEqual(1);
	}

	async function expectTitleEllipsizes(button: Locator): Promise<void> {
		const geometry = await button.evaluate((btn) => {
			const titleEl = btn.querySelector("th strong") as HTMLElement;
			const amountEl = btn
				.closest("tr")
				?.querySelector("td strong") as HTMLElement;
			return {
				titleScroll: titleEl.scrollWidth,
				titleClient: titleEl.clientWidth,
				textOverflow: getComputedStyle(titleEl).textOverflow,
				titleAttr: titleEl.getAttribute("title"),
				amountScroll: amountEl.scrollWidth,
				amountClient: amountEl.clientWidth,
			};
		});
		expect(geometry.titleScroll).toBeGreaterThan(geometry.titleClient);
		expect(geometry.textOverflow).toBe("ellipsis");
		expect(geometry.titleAttr).toBeTruthy();
		expect(geometry.amountScroll).toBeLessThanOrEqual(
			geometry.amountClient + 1,
		);
	}

	for (const width of [1280, 390, 320]) {
		await page.setViewportSize({ width, height: 844 });
		await expectSheetFits();
		await expectTitleEllipsizes(rowButton(spacedTitle));
		await expectTitleEllipsizes(rowButton(tokenTitle));
		await expectTitleEllipsizes(rowButton(cashTitle));

		await drawer.getByRole("tab", { name: /^Spending/ }).click();
		await expectSheetFits();
		const merchant = drawer
			.locator("button[aria-expanded]")
			.filter({ hasText: spacedTitle })
			.first();
		await expect(merchant).toBeVisible();
		const label = await merchant.evaluate((btn, title) => {
			const node = [...btn.querySelectorAll("span")].find(
				(span) => span.getAttribute("title") === title,
			) as HTMLElement;
			return {
				scroll: node.scrollWidth,
				client: node.clientWidth,
				textOverflow: getComputedStyle(node).textOverflow,
				titleAttr: node.getAttribute("title"),
			};
		}, spacedTitle);
		expect(label.scroll).toBeGreaterThan(label.client);
		expect(label.textOverflow).toBe("ellipsis");
		expect(label.titleAttr).toBe(spacedTitle);

		const drillToggle = drawer
			.locator("button[aria-expanded]")
			.filter({ hasText: "Uncategorized" })
			.first();
		if ((await drillToggle.getAttribute("aria-expanded")) === "false")
			await drillToggle.click();
		await expect(rowButton(spacedTitle)).toBeVisible();
		await expectSheetFits();
		await expectTitleEllipsizes(rowButton(spacedTitle));

		await drawer.getByRole("tab", { name: /^Details/ }).click();
		await expectSheetFits();
	}
});

test.describe("side sheet narrow layout", () => {
	test.use({ viewport: { width: 390, height: 844 } });
	test("transaction detail sheet fits the mobile viewport", async ({
		page,
	}) => {
		const { sheet } = await openTransactionDetail(page);
		const box = await sheet.boundingBox();
		expect(box).not.toBeNull();
		expect(box!.width).toBeLessThanOrEqual(390);
	});
});
