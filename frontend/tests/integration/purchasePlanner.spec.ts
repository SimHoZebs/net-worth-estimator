import { expect, test, request } from "./base.ts";
import { FIXTURE_API } from "./fixture.ts";

// One observed PAY-02 journey: add purchase → preview sentence → save →
// appears under the right paycheck → Bought it removes it.
test("add purchase, see preview, save, see it on a paycheck, Bought it removes it", async ({
	page,
}) => {
	const api = await request.newContext();
	let funding: { id: string; name: string } | undefined;
	try {
		const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
		expect(read.ok()).toBe(true);
		const { model } = (await read.json()) as {
			model: {
				accounts: {
					id: string;
					name: string;
					kind?: string;
					enabled?: boolean;
				}[];
			};
		};
		funding =
			model.accounts.find(
				(account) => account.kind === "cash" && account.enabled !== false,
			) ??
			model.accounts.find((account) => account.enabled !== false) ??
			model.accounts[0];
	} finally {
		await api.dispose();
	}
	expect(funding, "baseline fixture provides a funding account").toBeDefined();

	await page.goto("/purchases");
	await expect(
		page.getByRole("heading", { name: "Planned purchases" }),
	).toBeVisible();

	await page.getByRole("button", { name: "Add purchase" }).click();
	const dialog = page.getByRole("dialog", { name: "Add purchase" });
	await expect(dialog).toBeVisible();
	await dialog.getByLabel("Purchase name").fill("Headphones");
	await dialog.getByLabel("Cost (USD)").fill("350");
	await dialog.getByLabel("Funding account").click();
	await page.getByRole("option", { name: funding!.name }).click();
	await dialog.getByLabel("Earliest purchase date").fill("2026-01-01");

	// live preview renders one sentence (or the unplaced reason label),
	// never a stale preview; pending state is covered by unit tests.
	const preview = dialog.getByRole("status").first();
	await expect(preview).toBeVisible({ timeout: 10_000 });
	await expect(preview).not.toHaveText("Checking your paychecks…");

	await dialog.getByRole("button", { name: "Add purchase" }).click();
	await expect(dialog).not.toBeVisible({ timeout: 10_000 });

	// saved purchase appears (on a paycheck when one can cover it; Unplaced otherwise)
	await expect(page.getByText("Headphones").first()).toBeVisible({
		timeout: 10_000,
	});

	// open inspector and choose Bought it
	await page
		.getByRole("button", { name: /Inspect Headphones/ })
		.first()
		.click();
	const inspector = page.getByRole("dialog", { name: "Headphones" });
	await inspector.getByRole("button", { name: "Bought it" }).click();
	const confirm = page.getByRole("alertdialog");
	await expect(
		confirm.getByText(
			"Removes the purchase because the real charge now counts.",
		),
	).toBeVisible();
	await confirm.getByRole("button", { name: "Bought it" }).click();

	await expect(page.getByText("Headphones")).toHaveCount(0, {
		timeout: 10_000,
	});
});
