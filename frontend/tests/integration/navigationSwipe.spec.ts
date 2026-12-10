import type { CDPSession } from "@playwright/test";
import { expect, test, type Page } from "./base.ts";

async function swipe(
	cdp: CDPSession,
	from: { x: number; y: number },
	to: { x: number; y: number },
) {
	await cdp.send("Input.dispatchTouchEvent", {
		type: "touchStart",
		touchPoints: [from],
	});
	for (let step = 1; step <= 12; step++) {
		await cdp.send("Input.dispatchTouchEvent", {
			type: "touchMove",
			touchPoints: [
				{
					x: from.x + ((to.x - from.x) * step) / 12,
					y: from.y + ((to.y - from.y) * step) / 12,
				},
			],
		});
		// Allow Chromium to perform native scrolling between touch updates.
		await new Promise((resolve) => setTimeout(resolve, 20));
	}
	await cdp.send("Input.dispatchTouchEvent", {
		type: "touchEnd",
		touchPoints: [],
	});
}

async function mobilePage(page: Page) {
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto("/transactions");
	await expect(
		page.getByRole("button", { name: "Toggle Sidebar" }),
	).toBeVisible();
	const cdp = await page.context().newCDPSession(page);
	await cdp.send("Emulation.setTouchEmulationEnabled", { enabled: true });
	return cdp;
}

test("rightward mobile swipe opens larger navigation and a link dismisses it", async ({
	page,
}) => {
	const cdp = await mobilePage(page);
	await swipe(cdp, { x: 90, y: 100 }, { x: 300, y: 105 });
	const sidebar = page.getByRole("dialog", { name: "Sidebar", exact: true });
	await expect(sidebar).toBeVisible();
	const accounts = sidebar.getByRole("link", { name: "Accounts", exact: true });
	const dimensions = await accounts.evaluate((element) => ({
		height: element.getBoundingClientRect().height,
	}));
	expect(dimensions.height).toBeGreaterThanOrEqual(44);
	await accounts.click();
	await expect(page).toHaveURL(/\/accounts$/);
	await expect(sidebar).toBeHidden();
	await page.getByRole("button", { name: "Toggle Sidebar" }).click();
	await expect(sidebar).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(sidebar).toBeHidden();
});
