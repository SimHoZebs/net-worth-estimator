import { expect, request, test, type Locator, type Page } from "./base.ts";
import { FIXTURE_API, seedSharingFixture } from "./fixture.ts";

// Observed on a 390px viewport after the CardHeader/CardAction composition:
// the connected SimpleFIN header kept its two-column grid, the CardAction
// controls claimed the second column beside the title, and the heading plus
// its description crushed against (and overlapped) the Sync now / Open
// SimpleFIN Bridge controls.
const SYNTHETIC_ACCESS_URL =
	"https://synthetic:fixture-only@bridge.invalid/simplefin";

async function seedSyncCredential(): Promise<void> {
	// The fixture API has no sync runner: the parse/store-only access-URL
	// branch performs no network call, so this is store-only seeding.
	const api = await request.newContext();
	try {
		const response = await api.post(
			`${FIXTURE_API}/v1/sync/simplefin/credential`,
			{ data: { accessUrl: SYNTHETIC_ACCESS_URL } },
		);
		if (!response.ok())
			throw new Error(
				`sync credential seed failed: ${response.status()} ${await response.text()}`,
			);
	} finally {
		await api.dispose();
	}
}

type Box = { x: number; y: number; width: number; height: number };

function disjoint(a: Box, b: Box): boolean {
	return (
		a.x + a.width <= b.x ||
		b.x + b.width <= a.x ||
		a.y + a.height <= b.y ||
		b.y + b.height <= a.y
	);
}

function within(inner: Box, outer: Box, tolerance = 2): boolean {
	return (
		inner.x >= outer.x - tolerance &&
		inner.x + inner.width <= outer.x + outer.width + tolerance &&
		inner.y >= outer.y - tolerance &&
		inner.y + inner.height <= outer.y + outer.height + tolerance
	);
}

async function expectNoHorizontalOverflow(page: Page): Promise<void> {
	await expect
		.poll(() =>
			page.evaluate(
				() => document.documentElement.scrollWidth - window.innerWidth,
			),
		)
		.toBeLessThanOrEqual(0);
}

test.describe("sync provider header narrow layout", () => {
	test.use({ viewport: { width: 390, height: 844 } });
	// The connected card renders from the credential alone, even when the
	// server has not enabled sync for the user (the read-only warning and
	// quota note may vary; the header composition must not).
	test("connected header stacks controls below the title", async ({ page }) => {
		await seedSyncCredential();
		await page.goto("/sources");
		const heading = page.getByRole("heading", {
			name: "SimpleFIN Connected",
			exact: true,
		});
		await expect(heading).toBeVisible();
		const card = heading.locator("xpath=ancestor::*[@data-slot='card'][1]");
		const description = card.locator('[data-slot="card-description"]');
		await expect(description).toBeVisible();
		expect((await description.textContent())?.trim().length).toBeGreaterThan(0);
		const action = card.locator('[data-slot="card-action"]');
		await expect(
			action.getByRole("button", { name: "Sync now" }),
		).toBeVisible();
		await expect(
			action.getByRole("link", { name: /Open SimpleFIN Bridge/ }),
		).toBeVisible();
		const headingBox = await heading.boundingBox();
		const descriptionBox = await description.boundingBox();
		const actionBox = await action.boundingBox();
		const cardBox = await card.boundingBox();
		expect(headingBox).not.toBeNull();
		expect(descriptionBox).not.toBeNull();
		expect(actionBox).not.toBeNull();
		expect(cardBox).not.toBeNull();
		// Narrow viewports stack the controls under the title block instead
		// of crushing beside it.
		expect(disjoint(headingBox!, actionBox!)).toBe(true);
		expect(disjoint(descriptionBox!, actionBox!)).toBe(true);
		expect(actionBox!.y).toBeGreaterThanOrEqual(
			Math.max(
				headingBox!.y + headingBox!.height,
				descriptionBox!.y + descriptionBox!.height,
			) - 2,
		);
		// The controls stay inside the card.
		expect(within(headingBox!, cardBox!)).toBe(true);
		expect(within(actionBox!, cardBox!)).toBe(true);
	});
});

for (const width of [320, 390]) {
	test.describe(`scrollable tab lists narrow layout at ${width}px`, () => {
		test.use({ viewport: { width, height: 700 } });
		// Observed at 320px: the scrollable line-variant tab lists kept the
		// stock centered layout while going full width, so the centered row
		// overflowed both edges and the first tab started left of the scrollport
		// with no way to scroll back to it.
		// The ends are found by position so the check covers whatever tabs the
		// list holds, never their names or order.
		async function expectEndsReachable(page: Page, listName: string) {
			const list = page.getByRole("tablist", { name: listName });
			await expect(list).toBeVisible();
			const tabs = list.getByRole("tab");
			expect(await tabs.count()).toBeGreaterThan(1);
			const first = tabs.first();
			const last = tabs.last();
			// Fresh list rect per check: panel content swaps can shift layout
			// widths, and stale rects would assert against a dead scrollport.
			async function expectContained(tab: Locator) {
				const box = await list.boundingBox();
				expect(box).not.toBeNull();
				const tabBox = await tab.boundingBox();
				expect(tabBox).not.toBeNull();
				expect(tabBox!.x).toBeGreaterThanOrEqual(box!.x - 1);
				expect(tabBox!.x + tabBox!.width).toBeLessThanOrEqual(
					box!.x + box!.width + 1,
				);
			}
			// Exact keyboard-only path, no scrollIntoView/click normalization:
			// establish on the first tab, End to the last, Enter to select it,
			// Home back, Space to select the first tab.
			await first.click();
			await expect(first).toHaveAttribute("aria-selected", "true");
			await expectContained(first);
			await page.keyboard.press("End");
			await expect(last).toBeFocused();
			await page.keyboard.press("Enter");
			await expect(last).toHaveAttribute("aria-selected", "true");
			await expectContained(last);
			await page.keyboard.press("Home");
			await expect(first).toBeFocused();
			await page.keyboard.press("Space");
			await expect(first).toHaveAttribute("aria-selected", "true");
			await expectContained(first);
			// No vertical travel at any point of the keyboard sequence.
			expect(await list.evaluate((el) => (el as HTMLElement).scrollTop)).toBe(
				0,
			);
			// The reselected first tab shows its own panel.
			const panel = await first.getAttribute("aria-controls");
			expect(panel).toBeTruthy();
			await expect(page.locator(`[id="${panel}"]`)).toBeVisible();
		}

		test("sources tabs keep every tab reachable", async ({ page }) => {
			await page.goto("/sources");
			await expectEndsReachable(page, "Configuration sections");
		});
	});
}

test.describe("scrollable tab strips have no vertical scroll", () => {
	test.use({ viewport: { width: 320, height: 700 } });
	// The selected line-tab underline and the focus ring paint below the
	// fixed-height strip. With overflow-x: auto the computed overflow-y used
	// to be auto, opening a vertical scroll container; the strip now
	// reserves room below the tabs instead, so nothing overflows vertically
	// and scrollTop can never move.
	async function expectNoVerticalScroll(page: Page, listName: string) {
		const list = page.getByRole("tablist", { name: listName });
		await expect(list).toBeVisible();
		const metrics = await list.evaluate((el) => ({
			scrollHeight: el.scrollHeight,
			clientHeight: el.clientHeight,
		}));
		expect(metrics.scrollHeight).toBeLessThanOrEqual(metrics.clientHeight);
		const stuck = await list.evaluate((el) => {
			el.scrollTop = 40;
			const afterSet = (el as HTMLElement).scrollTop;
			el.scrollBy({ top: 50 });
			const afterScrollBy = (el as HTMLElement).scrollTop;
			(el as HTMLElement).scrollTop = 0;
			return { afterSet, afterScrollBy };
		});
		expect(stuck.afterSet).toBe(0);
		expect(stuck.afterScrollBy).toBe(0);
	}

	test("sources strip never scrolls vertically", async ({ page }) => {
		await page.goto("/sources");
		await expectNoVerticalScroll(page, "Configuration sections");
	});
});

test.describe("inbox navigation", () => {
	test.use({ viewport: { width: 390, height: 844 } });
	// The inbox has no status tabs: the default view is headed Inbox and
	// links to Archived, the archived view is headed Archived and links
	// back, and Activity is a native summary below the inbox list.
	test("archived view is reachable and returns to the inbox", async ({
		page,
	}) => {
		await seedSharingFixture("Household", "Alex Morgan", [
			{ name: "Navigation share", amount: "42.00" },
		]);
		await page.goto("/inbox");
		const heading = page.getByRole("heading", {
			name: "Inbox",
			exact: true,
		});
		await expect(heading).toBeVisible();
		await expect(page.getByText("Navigation share")).toBeVisible();
		await expect(page.getByText("Shared by Alex Morgan")).toBeVisible();
		await expect(page.getByText("Received")).toBeVisible();
		await expect(page.getByText("Transaction date")).toBeVisible();
		await expect(page.getByText("New", { exact: true })).toHaveCount(0);
		const card = page.getByRole("article", { name: /Shared transaction/ });
		await expect(card.getByRole("button")).toHaveCount(2);
		await expect(card.getByRole("button", { name: /accept/i })).toBeVisible();
		await expect(card.getByRole("button", { name: /decline/i })).toBeVisible();
		await expectNoHorizontalOverflow(page);
		await expect(
			page.getByRole("tablist", { name: "Inbox status" }),
		).toHaveCount(0);
		const activity = page
			.locator("details > summary")
			.filter({ hasText: "Activity" });
		await expect(activity).toHaveCount(1);
		await expect(activity).toBeVisible();
		await activity.click();
		await expect(
			page.getByRole("heading", { name: "Analysis", exact: true }),
		).toBeVisible();
		const headingBox = await heading.boundingBox();
		const activityBox = await activity.boundingBox();
		expect(headingBox).not.toBeNull();
		expect(activityBox).not.toBeNull();
		expect(activityBox!.y).toBeGreaterThan(headingBox!.y);

		await page.getByRole("button", { name: "Archived", exact: true }).click();
		await expect(
			page.getByRole("heading", { name: "Archived", exact: true }),
		).toBeVisible();
		await expect(
			page.getByRole("button", { name: "Back to inbox", exact: true }),
		).toBeVisible();
		await expect(heading).toBeHidden();
		await expect(activity).toHaveCount(0);

		await page
			.getByRole("button", { name: "Back to inbox", exact: true })
			.click();
		await expect(heading).toBeVisible();
		await expect(
			page.getByRole("button", { name: "Archived", exact: true }),
		).toBeVisible();
		await expect(activity).toBeVisible();
	});
});
