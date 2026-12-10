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

test("account About you searches a city and saves the profile", async ({
	page,
}) => {
	await page.goto("/sources#about-you");
	await expect(page.getByRole("heading", { name: "About you" })).toBeVisible();
	await expect(
		page.getByRole("navigation", { name: "Main navigation" }),
	).toBeVisible();
	const city = page.getByLabel("Current city");
	await city.fill("Par");
	const option = page.getByRole("option").first();
	await expect(option).toBeVisible();
	await option.click();
	expect(await city.inputValue()).toContain("Paris");
	await page.getByLabel("Monthly savings goal ($)").fill("400");
	await page.getByRole("button", { name: "Save about you" }).click();
	const saved = await readProfile();
	expect(saved.monthlySavingsGoal).toBe(400);
	expect(saved.statedAnnualIncome).toBeNull();
	expect((saved.city as { name?: string }).name).toBe("Paris");
});
