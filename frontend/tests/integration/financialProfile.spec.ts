import { expect, request, test } from "./base.ts";
import { FIXTURE_API } from "./fixture.ts";

async function readProfile() {
	const api = await request.newContext();
	try {
		const response = await api.get(`${FIXTURE_API}/v1/financial-profile`);
		expect(response.ok(), await response.text()).toBe(true);
		return (await response.json()).profile as Record<string, unknown>;
	} finally {
		await api.dispose();
	}
}

async function writeProfile(profile: Record<string, unknown>) {
	const api = await request.newContext();
	try {
		const response = await api.put(`${FIXTURE_API}/v1/financial-profile`, {
			data: profile,
		});
		expect(response.ok(), await response.text()).toBe(true);
	} finally {
		await api.dispose();
	}
}

const appNavigation = (page: import("@playwright/test").Page) =>
	page.getByRole("navigation", { name: "Main navigation" });
const anyDialog = (page: import("@playwright/test").Page) =>
	page.getByRole("dialog");

test("full-screen onboarding replaces the app shell, saves and skips in two steps, and does not reopen", async ({
	page,
}) => {
	const profile = await readProfile();
	await writeProfile({ ...profile, onboardedAt: null });

	await page.goto("/outlook");
	const navigation = appNavigation(page);
	await expect(navigation).toHaveCount(0);
	await expect(anyDialog(page)).toHaveCount(0);
	await expect(page.getByRole("main")).toBeVisible();
	await expect(page.getByText("Step 1 of 2")).toBeVisible();
	await expect(page.getByRole("heading", { name: "About you" })).toBeFocused();
	await expect(
		page.getByRole("button", { name: "Save & continue" }),
	).toBeVisible();
	await expect(
		page.getByRole("button", { name: "Skip", exact: true }),
	).toBeVisible();

	await page.getByLabel("Monthly savings goal ($)").fill("600");
	await page.getByRole("button", { name: "Save & continue" }).click();

	await expect(page.getByText("Step 2 of 2")).toBeVisible();
	await expect(
		page.getByRole("heading", { name: "Connect a bank" }),
	).toBeFocused();
	await expect(
		page.getByRole("button", { name: "Skip for now" }),
	).toBeVisible();
	await expect(page.getByRole("button", { name: "Done" })).toBeVisible();
	await expect(navigation).toHaveCount(0);
	await page.getByRole("button", { name: "Skip for now" }).click();

	await expect(navigation).toBeVisible();
	await expect(page.getByRole("heading", { name: "About you" })).toHaveCount(0);
	const stamped = await readProfile();
	expect(stamped.monthlySavingsGoal).toBe(600);
	expect(stamped.onboardedAt).not.toBeNull();

	await page.reload();
	await expect(appNavigation(page)).toBeVisible();
	await expect(page.getByText("Step 1 of 2")).toHaveCount(0);
});

test("Skip stamps step 1, and Done completes step 2", async ({ page }) => {
	const profile = await readProfile();
	await writeProfile({ ...profile, onboardedAt: null });
	await page.goto("/outlook");
	await page.getByRole("button", { name: "Skip", exact: true }).click();
	await expect(
		page.getByRole("heading", { name: "Connect a bank" }),
	).toBeVisible();
	const stamped = await readProfile();
	expect(stamped.onboardedAt).not.toBeNull();
	await page.getByRole("button", { name: "Done" }).click();
	await expect(appNavigation(page)).toBeVisible();
});

test("both steps share a centered column and sticky bottom action bars at 1280x800", async ({
	page,
}) => {
	await page.setViewportSize({ width: 1280, height: 800 });
	const profile = await readProfile();
	await writeProfile({ ...profile, onboardedAt: null });
	await page.goto("/outlook");
	const viewport = page.viewportSize()!;
	const main = page.getByRole("main");
	await expect(main).toBeVisible();
	await expect(anyDialog(page)).toHaveCount(0);
	await expect(page.locator('[data-slot="dialog-body"]')).toHaveCount(0);
	await expect(page.locator('[data-slot="dialog-footer"]')).toHaveCount(0);
	await expect(main).not.toHaveClass(/overflow-(hidden|y-auto|scroll)/);

	async function expectStepLayout(actionNames: string[]) {
		await page.evaluate(() => window.scrollTo(0, 0));
		const column = page.locator('[data-slot="onboarding-column"]');
		const columnBox = await column.boundingBox();
		expect(columnBox).not.toBeNull();
		const columnCenter = columnBox!.x + columnBox!.width / 2;
		expect(Math.abs(columnCenter - viewport.width / 2)).toBeLessThanOrEqual(4);
		expect(columnBox!.width).toBeGreaterThan(0);
		expect(columnBox!.width).toBeLessThanOrEqual(800);

		const footer = main.locator("footer").first();
		await expect(footer).toBeVisible();
		const footerStyle = await footer.evaluate((element) => {
			const style = getComputedStyle(element);
			return {
				position: style.position,
				bottom: style.bottom,
				borderTopWidth: style.borderTopWidth,
				backgroundColor: style.backgroundColor,
			};
		});
		expect(footerStyle.position).toBe("sticky");
		expect(footerStyle.bottom).toBe("0px");
		expect(Number.parseFloat(footerStyle.borderTopWidth)).toBeGreaterThan(0);
		expect(footerStyle.backgroundColor).not.toBe("transparent");
		expect(footerStyle.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");

		for (const name of actionNames) {
			const action = page.getByRole("button", { name, exact: true });
			await expect(action).toBeVisible();
			await expect(action).toBeInViewport();
			const box = await action.boundingBox();
			expect(box).not.toBeNull();
			expect(box!.x).toBeGreaterThanOrEqual(-1);
			expect(box!.y).toBeGreaterThanOrEqual(-1);
			expect(box!.x + box!.width).toBeLessThanOrEqual(viewport.width + 1);
			expect(box!.y + box!.height).toBeLessThanOrEqual(viewport.height + 1);
		}
		expect(await page.evaluate(() => window.scrollY)).toBe(0);
		return columnBox!.width;
	}

	const step1Width = await expectStepLayout(["Save & continue", "Skip"]);
	await page.getByRole("button", { name: "Save & continue" }).click();
	const step2Width = await expectStepLayout(["Skip for now", "Done"]);
	expect(Math.abs(step1Width - step2Width)).toBeLessThanOrEqual(1);
});

test("Escape closes only the city list; it does not dismiss or stamp onboarding", async ({
	page,
}) => {
	const profile = await readProfile();
	await writeProfile({ ...profile, onboardedAt: null });
	let puts = 0;
	page.on("request", (request) => {
		if (
			new URL(request.url()).pathname === "/v1/financial-profile" &&
			request.method() === "PUT"
		)
			puts += 1;
	});
	await page.goto("/outlook");
	await expect(page.getByRole("heading", { name: "About you" })).toBeVisible();
	const city = page.getByLabel("Current city");
	await city.fill("Par");
	await expect(page.getByRole("option").first()).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(page.getByRole("option")).toHaveCount(0);
	await expect(page.getByRole("heading", { name: "About you" })).toBeVisible();
	expect(puts).toBe(0);
	await page.keyboard.press("Escape");
	await expect(page.getByRole("heading", { name: "About you" })).toBeVisible();
	expect(puts).toBe(0);
});

test("a failed city search shows and announces the error", async ({ page }) => {
	await page.route("**/v1/cities*", async (route) => {
		await route.fulfill({
			status: 500,
			contentType: "application/json",
			body: JSON.stringify({ title: "Server error" }),
		});
	});
	await page.goto("/sources#about-you");
	await expect(page.getByRole("heading", { name: "About you" })).toBeVisible();
	await page.getByLabel("Current city").fill("Par");
	await expect(
		page.getByRole("alert").getByText("City search could not be loaded."),
	).toBeVisible();
});

test("account About you searches a city and saves the profile", async ({
	page,
}) => {
	await page.goto("/sources#about-you");
	await expect(page.getByRole("heading", { name: "About you" })).toBeVisible();
	await expect(
		page.getByRole("navigation", { name: "Main navigation" }),
	).toBeVisible();
	await expect(
		page.getByRole("link", { name: "GeoNames (CC BY 4.0)" }),
	).toHaveAttribute("href", "https://www.geonames.org");
	await expect(
		page
			.getByText(
				/Likely income:|Connect a bank and sync to estimate your income\./,
			)
			.first(),
	).toBeVisible();
	const city = page.getByLabel("Current city");
	await city.fill("Par");
	const option = page.getByRole("option").first();
	await expect(option).toBeVisible();
	await option.click();
	expect(await city.inputValue()).toContain("Paris");
	await page.getByLabel("Monthly savings goal ($)").fill("400");
	await page.getByRole("button", { name: "Save about you" }).click();
	await expect(page.getByText("About you updated.")).toBeVisible();
	const saved = await readProfile();
	expect(saved.monthlySavingsGoal).toBe(400);
	expect(saved.statedAnnualIncome).toBeNull();
	expect((saved.city as { name?: string }).name).toBe("Paris");
});
