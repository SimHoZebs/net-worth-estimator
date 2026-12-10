import { expect, test } from "./base.ts";

const CLOCK_START = new Date("2026-11-25T12:00:00.000Z");

test("a non-action success dismisses eventually", async ({ page }) => {
	await page.clock.install({ time: CLOCK_START });
	await page.goto("/accounts/checking");

	const bar = page.locator("[data-account-action-bar]");
	await expect(bar).toHaveCount(0);
	const name = page.getByLabel("Account name");
	await name.fill("Toast lifecycle checking");
	await expect(bar).toBeVisible();
	const save = bar.getByRole("button", { name: "Save changes" });
	await expect(save).toBeEnabled();
	await page.clock.pauseAt((await page.evaluate(() => Date.now())) + 100);

	const saved = page.waitForResponse(
		(response) =>
			new URL(response.url()).pathname === "/v1/accounts/checking" &&
			response.request().method() === "PATCH",
	);
	await save.click();
	expect((await saved).status()).toBe(200);

	const toast = page
		.locator('[data-slot="toast"]')
		.filter({ hasText: "Changes saved." });
	await toast.waitFor({ state: "attached" });
	await expect(toast).toBeVisible();
	await page.clock.runFor(20_000);
	await expect(toast).toHaveCount(0);
});

test("an action error remains available until closed", async ({ page }) => {
	const staleSyncAt = new Date(
		CLOCK_START.getTime() - 24 * 60 * 60 * 1000,
	).toISOString();
	await page.route("**/v1/status", async (route) => {
		const response = await route.fetch();
		const body = (await response.json()) as Record<string, unknown>;
		await route.fulfill({
			response,
			json: {
				...body,
				syncConfigured: true,
				lastSyncAt: staleSyncAt,
			},
		});
	});
	await page.clock.install({ time: CLOCK_START });
	await page.goto("/accounts");

	const staleSync = page
		.locator('[data-slot="sidebar-footer"]')
		.getByRole("button", { name: /Last synced .*Sync stale/ });
	await expect(staleSync).toBeVisible();
	await staleSync.click();

	const toast = page
		.locator('[data-slot="toast"]')
		.filter({ hasText: "Bank sync is stale." });
	await expect(toast).toBeVisible();
	const action = toast.locator('[data-slot="toast-action"]');
	await expect(action).toHaveText("Open bank sync");
	await expect(action).toBeVisible();

	await page.clock.pauseAt((await page.evaluate(() => Date.now())) + 100);
	await page.clock.runFor(20_000);
	await expect(toast).toBeVisible();
	await expect(action).toBeEnabled();

	await page.clock.resume();
	await toast.locator('[data-slot="toast-close"]').click();
	await expect(toast).toHaveCount(0);
});
