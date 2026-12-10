import { expect, test, type Locator, type Page } from "./base.ts";

// Observed regression: on narrow viewports the editor actions lived inside
// DialogContent's overflow-y-auto and scrolled below the fold. Editors are now
// full-screen mobile surfaces with a scrolling body and a fixed parent footer.
async function openEditor(page: Page, route: string, trigger: string | RegExp) {
	await page.goto(route);
	const button = page.getByRole("button", { name: trigger }).first();
	await expect(button).toBeVisible();
	await button.click();
	const dialog = page.locator(
		'[data-slot="dialog-content"][data-full-screen-mobile]',
	);
	await expect(dialog).toBeVisible();
	return dialog;
}

async function assertFooterLayout(page: Page, dialog: Locator) {
	const viewport = page.viewportSize();
	if (!viewport) throw new Error("viewport missing");
	const body = dialog.locator('[data-slot="dialog-body"]');
	const footer = dialog.locator("[data-editor-action-bar]");
	await expect(body).toHaveCount(1);
	await expect(footer).toHaveCount(1);
	const footerBox = await footer.boundingBox();
	expect(footerBox).not.toBeNull();
	// The footer stays inside the viewport, with no horizontal overflow.
	expect(footerBox!.x).toBeGreaterThanOrEqual(0);
	expect(footerBox!.x + footerBox!.width).toBeLessThanOrEqual(
		viewport.width + 1,
	);
	expect(footerBox!.y).toBeGreaterThanOrEqual(0);
	expect(footerBox!.y + footerBox!.height).toBeLessThanOrEqual(
		viewport.height + 1,
	);
	await expect(footer.getByRole("button", { name: "Cancel" })).toBeVisible();
	await expect(
		footer.getByRole("button", { name: /^(Add|Save)/ }),
	).toBeVisible();
	const overflow = await page.evaluate(() => ({
		document: document.documentElement.scrollWidth,
		viewport: window.innerWidth,
	}));
	expect(overflow.document).toBeLessThanOrEqual(overflow.viewport + 1);
	// The body owns scrolling; the footer stays stationary while it scrolls.
	const initialFooterY = footerBox!.y;
	const scroll = await body.evaluate((el) => {
		const before = el.scrollTop;
		el.scrollTop = el.scrollHeight;
		return {
			before,
			after: el.scrollTop,
			overflowY: getComputedStyle(el).overflowY,
		};
	});
	expect(scroll.overflowY).toBe("auto");
	if (scroll.after > scroll.before) {
		const afterScroll = await footer.boundingBox();
		expect(afterScroll!.y).toBeCloseTo(initialFooterY, 0);
	}
}

async function openDebtEditor(page: Page) {
	const dialog = await openEditor(page, "/accounts", "Add account");
	const body = dialog.locator('[data-slot="dialog-body"]');
	await body.getByRole("combobox", { name: "Account type" }).click();
	await page.getByRole("option", { name: "Debt" }).click();
	await expect(body.getByText("Amount owed")).toBeVisible();
	return dialog;
}

test.describe("editor dialog mobile layout", () => {
	test.use({ viewport: { width: 390, height: 844 } });

	test("add transaction keeps its action footer in view", async ({ page }) => {
		await assertFooterLayout(
			page,
			await openEditor(page, "/transactions", "Add transaction"),
		);
	});

	test("debt account keeps its action footer in view", async ({ page }) => {
		await assertFooterLayout(page, await openDebtEditor(page));
	});
});

test.describe("editor dialog very narrow layout", () => {
	test.use({ viewport: { width: 320, height: 700 } });

	test("transaction footer still submits from outside the scroll region", async ({
		page,
	}) => {
		const dialog = await openEditor(page, "/transactions", "Add transaction");
		const body = dialog.locator('[data-slot="dialog-body"]');
		await body.getByLabel("Transaction name").fill("Footer layout charge");
		await body.getByLabel("Amount").fill("42");
		await body.getByRole("combobox", { name: "To" }).click();
		await page.getByRole("option", { name: "Everyday checking" }).click();
		const save = dialog.getByRole("button", { name: "Add transaction" });
		await expect(save).toBeEnabled();
		const saved = page.waitForResponse(
			(response) =>
				response.url().includes("/v1/transactions") &&
				response.request().method() === "POST",
		);
		await save.click();
		expect([200, 201]).toContain((await saved).status());
		await expect(dialog).toBeHidden();
	});

	test("clean Escape closes the full-screen editor and restores focus", async ({
		page,
	}) => {
		await page.goto("/transactions");
		const trigger = page
			.getByRole("button", { name: "Add transaction" })
			.first();
		await expect(trigger).toBeVisible();
		await trigger.click();
		const dialog = page.locator(
			'[data-slot="dialog-content"][data-full-screen-mobile]',
		);
		await expect(dialog).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(dialog).toBeHidden();
		await expect(trigger).toBeFocused();
	});

	test("debt account cancel keeps the parent discard guard", async ({
		page,
	}) => {
		const dialog = await openDebtEditor(page);
		const cancel = dialog.getByRole("button", { name: "Cancel" });
		await cancel.click();
		const confirm = page.getByRole("alertdialog", {
			name: "Discard changes?",
		});
		await expect(confirm).toBeVisible();
		await confirm.getByRole("button", { name: "Continue editing" }).click();
		await expect(dialog).toBeVisible();
		await cancel.click();
		await confirm.getByRole("button", { name: "Discard changes" }).click();
		await expect(dialog).toBeHidden();
	});
});
