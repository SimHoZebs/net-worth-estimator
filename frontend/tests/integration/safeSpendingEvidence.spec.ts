import { expect, request, test, type APIRequestContext } from "./base.ts";
import { FIXTURE_API, stampFixtureOnboarding } from "./fixture.ts";

const AS_OF = "2026-11-15";
const OBSERVED_AT = Date.parse("2026-11-14T18:00:00Z") / 1000;

// Seed cash ledger. The route patches and assertions below echo these same
// figures instead of repeating literals, so the spec derives from the seeded
// ledger.
const EVIDENCE_POSTED_BALANCE = 1608.05;
const EVIDENCE_AVAILABLE_BALANCE = 1244.43;

const amount = (value: number) => ({
	resolver: "expression",
	config: { expression: String(value) },
	inputs: {},
});

const utcDayStart = () => {
	const now = new Date();
	return (
		Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()) / 1000
	);
};

// Synthetic reproduction: a newer investment observation must not advance the
// checking cut, today's bills must survive, and Nov 30 income is not cash now.
async function seedEvidence(api: APIRequestContext, billADate = "2026-11-20") {
	const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
		data: { bankTransactions: [] },
	});
	expect(reset.ok(), await reset.text()).toBe(true);
	await stampFixtureOnboarding(api);
	const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
	expect(read.ok()).toBe(true);
	const { model: baseline } = await read.json();
	const accounts = [
		{ id: "evidence-checking", name: "Synthetic checking", kind: "cash" },
		{
			id: "evidence-investment",
			name: "Synthetic investment",
			kind: "investment",
		},
		{ id: "evidence-card", name: "Synthetic card", kind: "credit_card" },
	].map((account) => ({
		...account,
		enabled: true,
		minBalance: account.kind === "cash" ? 0 : null,
		maxBalance: account.kind === "debt" ? 0 : null,
		statementClosingDay: account.kind === "credit_card" ? 19 : null,
		statementClosingDaySource: account.kind === "credit_card" ? "owner" : null,
		kindSource: null,
		color: "#2f6f4f",
		display: {
			name: account.name,
			components: [{ accountId: account.id, role: "primary" }],
			interestScheduleId: "",
			paymentScheduleId: "",
		},
	}));
	const schedule = (id: string, name: string, value: number, day: number) => ({
		id,
		name,
		sourceAccountId: "evidence-checking",
		destinations: [],
		amount: amount(value),
		recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
		startDate: `2026-11-${String(day).padStart(2, "0")}`,
		endDate: null,
		annualCap: null,
		priority: 1,
		enabled: true,
	});
	const schedules = [
		schedule("evidence-today-a", "Synthetic due today A", 711.12, 15),
		schedule("evidence-today-b", "Synthetic due today B", 98.92, 15),
		{
			...schedule("evidence-future-a", "Synthetic later bill A", 400, 20),
			startDate: billADate,
		},
		schedule("evidence-future-b", "Synthetic later bill B", 159.89, 23),
		schedule("evidence-future-c", "Synthetic later bill C", 91.08, 27),
		{
			...schedule("evidence-salary", "Synthetic future salary", 400, 30),
			sourceAccountId: null,
			destinations: ["evidence-checking"],
		},
	];
	const transactions: Record<string, unknown>[] = [
		{
			id: "01900000-0000-7000-8000-00000000e001",
			name: "Synthetic card charge",
			sourceAccountId: "evidence-card",
			destinations: [],
			amount: amount(50),
			transactionTime: utcDayStart(),
			postedTime: utcDayStart(),
			enabled: true,
		},
	];
	const imported = await api.post(`${FIXTURE_API}/v1/model/import`, {
		data: {
			model: {
				...baseline,
				accounts: [...baseline.accounts, ...accounts],
				checkpoints: [
					...baseline.checkpoints,
					{
						AccountId: "evidence-investment",
						Balance: 10000,
						source: "user",
						observedAt: Date.parse("2026-11-15T09:00:00Z") / 1000,
					},
					{
						AccountId: "evidence-card",
						Balance: -50,
						source: "user",
						observedAt: OBSERVED_AT,
					},
				],
				transactions: [...baseline.transactions, ...transactions],
				schedules: [...baseline.schedules, ...schedules],
			},
		},
	});
	expect(imported.ok(), await imported.text()).toBe(true);
	const observations = await api.post(
		`${FIXTURE_API}/__fixture/cash-observations`,
		{
			data: {
				checkpoints: [
					{
						accountId: "evidence-checking",
						postedBalance: EVIDENCE_POSTED_BALANCE,
						availableBalance: EVIDENCE_AVAILABLE_BALANCE,
						observedAt: OBSERVED_AT,
					},
				],
			},
		},
	);
	expect(observations.ok(), await observations.text()).toBe(true);
	const settings = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
		data: {
			cardAccountIds: ["evidence-card"],
			cashAccountIds: ["evidence-checking"],
			incomeScheduleIds: ["evidence-salary"],
			billScheduleIds: null,
		},
	});
	expect(settings.ok(), await settings.text()).toBe(true);
}

const TRANSFER_PAYMENT_ID = "01900000-0000-7000-8000-00000000e010";
const TRANSFER_CARD_LEG_ID = "01900000-0000-7000-8000-00000000e011";

// Seeds a cash payment and its card leg as plain transactions with no
// confirmed transfer link between them.
async function seedUnlinkedCashTransfer(api: APIRequestContext) {
	await seedEvidence(api);
	const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
	expect(read.ok(), await read.text()).toBe(true);
	const { model } = await read.json();
	const transferTime = utcDayStart();
	const imported = await api.post(`${FIXTURE_API}/v1/model/import`, {
		data: {
			model: {
				...model,
				transactions: [
					...model.transactions,
					{
						id: TRANSFER_PAYMENT_ID,
						name: "Synthetic confirmed cash payment",
						sourceAccountId: "evidence-checking",
						destinations: null,
						amount: amount(80),
						transactionTime: transferTime,
						postedTime: transferTime,
						enabled: true,
					},
					{
						id: TRANSFER_CARD_LEG_ID,
						name: "Synthetic confirmed card leg",
						sourceAccountId: null,
						destinations: ["evidence-card"],
						amount: amount(80),
						transactionTime: transferTime + 60,
						postedTime: transferTime + 60,
						enabled: true,
					},
				],
			},
		},
	});
	expect(imported.ok(), await imported.text()).toBe(true);
}

// A posted transaction linked to the exact schedule occurrence settles that
// bill. No amount/date guessing is involved. The salary starts in the past so
// the first ledger period has begun and the recorded payment falls inside it.
async function seedConfirmedBill(
	api: APIRequestContext,
	today: string,
	payday: string,
) {
	const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
		data: { bankTransactions: [] },
	});
	expect(reset.ok(), await reset.text()).toBe(true);
	await stampFixtureOnboarding(api);
	const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
	expect(read.ok()).toBe(true);
	const { model: baseline } = await read.json();
	const checking = {
		id: "evidence-checking",
		name: "Synthetic checking",
		kind: "cash",
		enabled: true,
		minBalance: 0,
		maxBalance: null,
		statementClosingDay: null,
		statementClosingDaySource: null,
		kindSource: null,
		color: "#2f6f4f",
		display: {
			name: "Synthetic checking",
			components: [{ accountId: "evidence-checking", role: "primary" }],
			interestScheduleId: "",
			paymentScheduleId: "",
		},
	};
	const bill = {
		id: "evidence-bill",
		name: "Synthetic confirmed bill",
		sourceAccountId: "evidence-checking",
		destinations: null,
		amount: amount(100),
		recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
		startDate: today,
		endDate: null,
		annualCap: null,
		priority: 1,
		enabled: true,
	};
	const salary = {
		...bill,
		id: "evidence-salary",
		name: "Synthetic future salary",
		sourceAccountId: null,
		destinations: ["evidence-checking"],
		startDate: payday,
	};
	const posted = Math.floor(Date.now() / 1000) - 120;
	const payment = {
		id: "01900000-0000-7000-8000-00000000c001",
		name: "Synthetic linked payment",
		sourceAccountId: "evidence-checking",
		destinations: null,
		amount: amount(100),
		transactionTime: posted,
		postedTime: posted,
		enabled: true,
		claim: { scheduleId: bill.id, occurrenceDate: today },
	};
	const imported = await api.post(`${FIXTURE_API}/v1/model/import`, {
		data: {
			model: {
				...baseline,
				accounts: [...baseline.accounts, checking],
				schedules: [...baseline.schedules, bill, salary],
				transactions: [...baseline.transactions, payment],
			},
		},
	});
	expect(imported.ok(), await imported.text()).toBe(true);
	const observations = await api.post(
		`${FIXTURE_API}/__fixture/cash-observations`,
		{
			data: {
				checkpoints: [
					{
						accountId: "evidence-checking",
						postedBalance: 1000,
						availableBalance: 900,
						observedAt: Math.floor(Date.now() / 1000) - 120,
					},
				],
			},
		},
	);
	expect(observations.ok(), await observations.text()).toBe(true);
	const settings = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
		data: {
			cardAccountIds: [],
			cashAccountIds: ["evidence-checking"],
			incomeScheduleIds: ["evidence-salary"],
			billScheduleIds: [bill.id],
		},
	});
	expect(settings.ok(), await settings.text()).toBe(true);
}

test("transactions wait for the spending review without blocking the budget", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedUnlinkedCashTransfer(api);
		let releaseReview!: () => void;
		const reviewReady = new Promise<void>((resolve) => {
			releaseReview = resolve;
		});
		await page.route("**/v1/spending-review", async (route) => {
			const response = await route.fetch();
			await reviewReady;
			await route.fulfill({ response });
		});
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.goto("/outlook?detail=safe-spending&tab=details");
		// The modal drawer makes the background card inert, so assert its
		// rendered state through DOM locators rather than the accessibility tree.
		const card = page.locator('[role="region"][aria-label="Safe spending"]');
		await expect(card.getByTestId("spare-cash")).toBeVisible();
		const action = card.locator("button").filter({
			hasText: /^Details/,
		});
		await expect(action).toBeVisible();
		await expect(action).toBeEnabled();
		await expect(action).toHaveText("Details");
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(drawer.getByText("Loading transactions…")).toBeVisible();
		await expect(drawer.getByText("Spent", { exact: true })).toHaveCount(0);
		await expect(
			drawer.getByRole("heading", { name: "Spending on open statements" }),
		).toHaveCount(0);
		await expect(
			drawer.getByRole("heading", { name: "Cash payments this period" }),
		).toHaveCount(0);
		releaseReview();
		await expect(
			drawer.getByRole("heading", { name: "Spending on open statements" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", {
				name: /^View Synthetic card charge /,
			}),
		).toBeVisible();
		await expect(action).toHaveText("Details");
		await expect(
			drawer.getByRole("tab", { name: /^Details/ }),
		).toHaveAccessibleName("Details 2");
	} finally {
		api.dispose();
	}
});

test("a failed spending review keeps the budget usable and retries in the drawer", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedUnlinkedCashTransfer(api);
		let failReview = true;
		await page.route("**/v1/spending-review", async (route) => {
			if (failReview)
				await route.fulfill({
					status: 500,
					contentType: "application/json",
					body: JSON.stringify({ error: "synthetic review failure" }),
				});
			else await route.continue();
		});
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.goto("/outlook");
		const cardRegion = page.locator(
			'[role="region"][aria-label="Safe spending"]',
		);
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("spare-cash")).toBeVisible();
		const action = cardRegion.locator("button").filter({
			hasText: /^Details/,
		});
		await expect(action).toBeVisible();
		await expect(action).toBeEnabled();
		await expect(action).toHaveText("Details");
		await page.goto("/outlook?detail=safe-spending&tab=details");
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		const alert = drawer.getByRole("alert", {
			name: "Safe spending transactions",
		});
		await expect(alert).toBeVisible();
		await expect(
			alert.getByText(
				"Transactions could not be loaded. The Safe Spending budget is still available.",
			),
		).toBeVisible();
		await expect(drawer.getByText("Spent", { exact: true })).toHaveCount(0);
		await expect(
			drawer.getByRole("heading", { name: "Cash payments this period" }),
		).toHaveCount(0);
		failReview = false;
		await alert.getByRole("button", { name: "Retry transactions" }).click();
		await expect(
			drawer.getByRole("heading", { name: "Spending on open statements" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", {
				name: /^View Synthetic card charge /,
			}),
		).toBeVisible();
		await expect(action).toHaveText("Details");
		await expect(
			drawer.getByRole("tab", { name: /^Details/ }),
		).toHaveAccessibleName("Details 2");
	} finally {
		api.dispose();
	}
});

test("a failed summary request stays retryable in the preview without data", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api);
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		// Keep every summary request failing until the error state has been
		// asserted: the query can refetch on rekey/focus independent of
		// retry, and a single succeeded request would render data instead
		// of the error. Clear the flag only when the retry click below is
		// meant to succeed.
		let failSummary = true;
		await page.route("**/v1/safe-spending-summary", async (route) => {
			if (failSummary)
				await route.fulfill({
					status: 500,
					contentType: "application/json",
					body: JSON.stringify({ error: "synthetic failure" }),
				});
			else await route.continue();
		});
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(
			card.getByText("Safe spending evidence could not be loaded."),
		).toBeVisible();
		await expect(card.getByTestId("spare-cash")).toHaveCount(0);
		const previewAction = card.getByRole("button", {
			name: /^Details(?:\s+\d+)?$/,
		});
		await expect(previewAction).toHaveCount(0);
		failSummary = false;
		await card.getByRole("button", { name: "Retry evidence" }).click();
		await expect(card.getByTestId("spare-cash")).toBeVisible();
		await expect(previewAction).toBeVisible();
	} finally {
		await api.dispose();
	}
});

test("a linked transaction confirms its bill and keeps a numeric allowance", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		const today = new Date().toISOString().slice(0, 10);
		const salaryStart = new Date(
			Date.parse(`${today}T00:00:00Z`) - 20 * 86_400_000,
		)
			.toISOString()
			.slice(0, 10);
		await seedConfirmedBill(api, today, salaryStart);
		await page.clock.setFixedTime(new Date(`${today}T12:00:00Z`));
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("spare-cash")).not.toHaveText("Unavailable");
		await card
			.getByRole("button", {
				name: /^Details(?:\s+\d+)?$/,
			})
			.click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(
			drawer.getByRole("heading", { name: "Spending on open statements" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", { name: /^View Synthetic linked payment / }),
		).toBeVisible();
		await expect(
			drawer.getByText("Synthetic confirmed bill").first(),
		).toBeVisible();
	} finally {
		await api.dispose();
	}
});
