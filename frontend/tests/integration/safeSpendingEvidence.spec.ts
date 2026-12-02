import { expect, request, test, type APIRequestContext } from "./base.ts";
import { FIXTURE_API } from "./fixture.ts";

const AS_OF = "2026-11-15";
const OBSERVED_AT = Date.parse("2026-11-14T18:00:00Z") / 1000;

// Seed cash ledger. The route patches and assertions below echo these same
// figures instead of repeating literals, so the spec derives from the seeded
// ledger.
const EVIDENCE_POSTED_BALANCE = 1608.05;
const EVIDENCE_AVAILABLE_BALANCE = 1244.43;

function isSummary(response: { url(): string }) {
	return new URL(response.url()).pathname === "/v1/safe-spending-summary";
}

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

// A closed statement needs its balance check inside that close's cycle. Use
// noon on the latest close that has actually completed, never a fixed old date
// or a future observation on the current closing day.
const latestClosedObservation = (now: Date) => {
	const close = new Date(
		Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), 19, 23, 59, 59),
	);
	if (close.getTime() > now.getTime()) {
		close.setUTCMonth(close.getUTCMonth() - 1);
	}
	close.setUTCHours(12, 0, 0, 0);
	return close.getTime() / 1000;
};

// Synthetic reproduction: a newer investment observation must not advance the
// checking cut, today's bills must survive, and Nov 30 income is not cash now.
async function seedEvidence(api: APIRequestContext, billADate = "2026-11-20") {
	const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
		data: { bankTransactions: [] },
	});
	expect(reset.ok(), await reset.text()).toBe(true);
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
		statementClosingDay: 19,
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
const confirmedTransferLink = {
	legA: TRANSFER_PAYMENT_ID,
	legB: TRANSFER_CARD_LEG_ID,
	actor: "owner",
	createdAt: 1,
	findingId: "synthetic-confirmed-transfer",
};

async function seedConfirmedCashTransfer(api: APIRequestContext) {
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

async function seedTrackedCard(api: APIRequestContext, payday: string) {
	const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
		data: { bankTransactions: [] },
	});
	expect(reset.ok(), await reset.text()).toBe(true);
	const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
	expect(read.ok()).toBe(true);
	const { model: baseline } = await read.json();
	const account = (id: string, name: string, kind: string) => ({
		id,
		name,
		kind,
		enabled: true,
		minBalance: 0,
		maxBalance: null,
		statementClosingDay: 19,
		color: "#2f6f4f",
		display: {
			name,
			components: [{ accountId: id, role: "primary" }],
			interestScheduleId: "",
			paymentScheduleId: "",
		},
	});
	const checking = account("evidence-checking", "Synthetic checking", "cash");
	const card = account(
		"evidence-synced-card",
		"Synthetic synced card",
		"credit_card",
	);
	const salary = {
		id: "evidence-salary",
		name: "Synthetic future salary",
		sourceAccountId: null,
		destinations: ["evidence-checking"],
		amount: amount(400),
		recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
		startDate: payday,
		endDate: null,
		annualCap: null,
		priority: 1,
		enabled: true,
	};
	const imported = await api.post(`${FIXTURE_API}/v1/model/import`, {
		data: {
			model: {
				...baseline,
				accounts: [...baseline.accounts, checking, card],
				checkpoints: [
					...baseline.checkpoints,
					{
						AccountId: "evidence-synced-card",
						Balance: -125,
						source: "user",
						observedAt: latestClosedObservation(new Date()),
					},
				],
				transactions: [...baseline.transactions],
				schedules: [...baseline.schedules, salary],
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
						observedAt: Math.floor(Date.now() / 1000) - 120,
					},
				],
			},
		},
	);
	expect(observations.ok(), await observations.text()).toBe(true);
	const settings = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
		data: {
			cardAccountIds: ["evidence-synced-card"],
			cashAccountIds: ["evidence-checking"],
			incomeScheduleIds: ["evidence-salary"],
			billScheduleIds: null,
		},
	});
	expect(settings.ok(), await settings.text()).toBe(true);
}

// A posted transaction linked to the exact schedule occurrence settles that
// bill. No amount/date guessing is involved.
async function seedConfirmedBill(
	api: APIRequestContext,
	today: string,
	payday: string,
) {
	const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
		data: { bankTransactions: [] },
	});
	expect(reset.ok(), await reset.text()).toBe(true);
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
		statementClosingDay: 19,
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

// Known cash and known bills, but a tracked card has no balance at the
// statement close. The allowance is withheld while before-payoff room is known.
async function seedFallbackNumeric(
	api: APIRequestContext,
	today: string,
	payday: string,
) {
	const reset = await api.post(`${FIXTURE_API}/__fixture/reset`, {
		data: { bankTransactions: [] },
	});
	expect(reset.ok(), await reset.text()).toBe(true);
	const read = await api.get(`${FIXTURE_API}/v1/financial-model`);
	expect(read.ok()).toBe(true);
	const { model: baseline } = await read.json();
	const account = (id: string, name: string) => ({
		id,
		name,
		kind: "cash",
		enabled: true,
		minBalance: 0,
		maxBalance: null,
		statementClosingDay: 19,
		color: "#2f6f4f",
		display: {
			name,
			components: [{ accountId: id, role: "primary" }],
			interestScheduleId: "",
			paymentScheduleId: "",
		},
	});
	const bill = {
		id: "evidence-bill",
		name: "Synthetic known bill",
		sourceAccountId: "evidence-checking",
		destinations: [],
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
	const imported = await api.post(`${FIXTURE_API}/v1/model/import`, {
		data: {
			model: {
				...baseline,
				accounts: [
					...baseline.accounts,
					account("evidence-checking", "Synthetic checking"),
					{
						...account("evidence-unknown-card", "Synthetic unknown card"),
						kind: "credit_card",
					},
				],
				schedules: [...baseline.schedules, bill, salary],
				// The unknown card carries no checkpoint at all, so its close
				// stays unknown under nearest-observation pricing; a checkpoint
				// after the close would now price it by reverse replay.
				checkpoints: [
					...baseline.checkpoints,
				],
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
						observedAt: Math.floor(Date.now() / 1000) - 86_400,
					},
				],
			},
		},
	);
	expect(observations.ok(), await observations.text()).toBe(true);
	const settings = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
		data: {
			cardAccountIds: ["evidence-unknown-card"],
			cardPayoffDay: Number(payday.slice(-2)),
			cashAccountIds: ["evidence-checking"],
			incomeScheduleIds: ["evidence-salary"],
			billScheduleIds: [bill.id],
		},
	});
	expect(settings.ok(), await settings.text()).toBe(true);
}

test("an explicitly tracked card keeps its statement payoff", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		const today = new Date().toISOString().slice(0, 10);
		const payday = new Date(Date.parse(`${today}T00:00:00Z`) + 11 * 86_400_000)
			.toISOString()
			.slice(0, 10);
		await seedTrackedCard(api, payday);
		const response = await api.get(`${FIXTURE_API}/v1/safe-spending-summary`);
		expect(response.ok(), await response.text()).toBe(true);
		const summary = await response.json();
		expect(summary.reasons ?? []).toEqual([]);
		expect(summary.cashAvailable).toBe(EVIDENCE_AVAILABLE_BALANCE);
		expect(summary.unpaidByPayday).toBe(0);
		expect(summary.bills).toEqual([]);
		expect(summary.fundingRoom).not.toBeNull();
		expect(summary.incomeFunded).not.toBeNull();
		expect(summary.forecastCashRoom).not.toBeNull();
		const stmtResponse = await api.get(
			`${FIXTURE_API}/v1/card-statements?accountId=evidence-synced-card`,
		);
		expect(stmtResponse.ok(), await stmtResponse.text()).toBe(true);
		const { statements } = await stmtResponse.json();
		expect(statements.length).toBeGreaterThan(0);
		const closed = statements
			.map((row: { statement: { kind: string } }) => row.statement)
			.find((statement: { kind: string }) => statement.kind === "closed");
		expect(closed?.balance).toBe(125);
		for (const row of statements) {
			expect(row.statement.accountId).toBe("evidence-synced-card");
		}

		await page.clock.setFixedTime(new Date(`${today}T12:00:00Z`));
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(
			card.getByRole("region", { name: "Cycle budget" }),
		).toBeVisible();
		await expect(
			card.getByRole("region", { name: "Next cycle spending" }),
		).toBeVisible();
		await card
			.getByRole("button", {
				name: /^(?:Transactions this cycle|\d+ transactions? this cycle)$/,
			})
			.click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(
			drawer.getByRole("heading", { name: "Spending this cycle" }),
		).toBeVisible();
		await expect(drawer.getByText("No spending this cycle yet.")).toBeVisible();
		await expect(drawer.getByText("Credit card payoffs")).toHaveCount(0);
	} finally {
		await api.dispose();
	}
});

test("a failed all-cards-deselected save stays dirty after recovery", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		const today = new Date().toISOString().slice(0, 10);
		const payday = new Date(Date.parse(`${today}T00:00:00Z`) + 11 * 86_400_000)
			.toISOString()
			.slice(0, 10);
		await seedTrackedCard(api, payday);
		const baseline = await api.put(`${FIXTURE_API}/v1/safe-spending-settings`, {
			data: {
				cycleStartDay: 20,
				cardPayoffDay: Number(payday.slice(-2)),
				savingsTarget: 0,
				cardAccountIds: null,
				cashAccountIds: ["evidence-checking"],
				incomeScheduleIds: ["evidence-salary"],
				billScheduleIds: null,
			},
		});
		expect(baseline.ok(), await baseline.text()).toBe(true);
		const savedBaseline = await api.get(
			`${FIXTURE_API}/v1/safe-spending-settings`,
		);
		expect((await savedBaseline.json()).settings.cardAccountIds).toBeNull();

		await page.clock.setFixedTime(new Date(`${today}T12:00:00Z`));
		await page.goto("/outlook?detail=safe-spending&tab=configure");
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		const card = drawer.getByRole("button", {
			name: /Synthetic synced card/,
		});
		const save = drawer.getByRole("button", { name: "Save", exact: true });
		const start = drawer.locator('input[name="cycleStartDay"]');
		await expect(start).toBeVisible();
		const startId = await start.getAttribute("id");
		await expect(card).toHaveAttribute("aria-pressed", "true");

		let failPut = true;
		let recoveredAccountIds: unknown;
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
			if (route.request().method() === "GET") {
				const response = await route.fetch();
				const body = await response.json();
				recoveredAccountIds = body.settings?.cardAccountIds;
				await route.fulfill({ response, json: body });
				return;
			}
			await route.continue();
		});

		await card.click();
		await expect(card).toHaveAttribute("aria-pressed", "false");
		await expect(card.getByText("Unsaved", { exact: true })).toBeVisible();
		const failed = page.waitForResponse(
			(response) =>
				new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
				response.request().method() === "PUT",
		);
		const recovered = page.waitForResponse(
			(response) =>
				new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
				response.request().method() === "GET",
		);
		await save.click();
		expect((await failed).status()).toBe(500);
		await recovered;

		await expect(drawer).toBeVisible();
		expect(recoveredAccountIds).toBeNull();
		await expect(start).toHaveAttribute("id", startId!);
		await expect(card).toHaveAttribute("aria-pressed", "false");
		await expect(card.getByText("Unsaved", { exact: true })).toBeVisible();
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
		const response = await retried;
		expect(response.ok()).toBe(true);
		expect(response.request().postDataJSON()).toMatchObject({
			cardAccountIds: [],
		});
		await expect(card.getByText("Unsaved", { exact: true })).toHaveCount(0);
		await expect(save).toBeDisabled();
	} finally {
		await api.dispose();
	}
});

test("the dated allowance and recorded transactions come from the server", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api);
		const response = await api.get(`${FIXTURE_API}/v1/safe-spending-summary`);
		expect(response.ok(), await response.text()).toBe(true);
		expect(response.headers()["cache-control"]).toContain("no-store");
		const summary = await response.json();
		const today = new Date(`${summary.cashAsOf}T12:00:00Z`);
		const year = today.getUTCFullYear();
		const month = today.getUTCMonth();
		const payoffIn = (monthIndex: number) => {
			const lastDay = new Date(Date.UTC(year, monthIndex + 1, 0)).getUTCDate();
			return new Date(Date.UTC(year, monthIndex, Math.min(30, lastDay), 12));
		};
		const payoffMonth = payoffIn(month) < today ? month + 1 : month;
		const payoffDate = payoffIn(payoffMonth).toISOString().slice(0, 10);
		const periodStart = payoffIn(payoffMonth - 1);
		periodStart.setUTCDate(periodStart.getUTCDate() + 1);
		const cycleLabel = (value: string) =>
			new Intl.DateTimeFormat("en-US", {
				month: "short",
				day: "numeric",
				year: "numeric",
				timeZone: "UTC",
			}).format(new Date(`${value}T12:00:00Z`));
		expect(summary).toMatchObject({
			paymentPeriodStart: periodStart.toISOString().slice(0, 10),
			payoffDate,
			cashAvailable: EVIDENCE_AVAILABLE_BALANCE,
		});
		expect(typeof summary.cycleStart).toBe("string");
		expect(typeof summary.cycleEnd).toBe("string");
		const expectedCaption = `${cycleLabel(summary.cycleStart)} – ${cycleLabel(summary.cycleEnd)}`;
		expect(summary).not.toHaveProperty("start");
		expect(summary).not.toHaveProperty("end");
		expect(summary).not.toHaveProperty("cashAfterBills");
		expect(summary).not.toHaveProperty("payday");
		expect(summary).not.toHaveProperty("expectedPay");
		expect(summary).not.toHaveProperty("safeToSpend");
		expect(summary).not.toHaveProperty("statementReserve");
		expect(summary).not.toHaveProperty("statements");
		expect(summary).not.toHaveProperty("status");
		expect(summary).not.toHaveProperty("baselines");
		expect(Array.isArray(summary.bills)).toBe(true);
		expect(summary.fundingRoom).not.toBeNull();
		expect(summary.incomeFunded).not.toBeNull();
		expect(summary.unpaidByPayday).not.toBeNull();
		expect(summary.forecastCashRoom).not.toBeNull();

		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		const browserSummary = page.waitForResponse(isSummary);
		await page.goto("/outlook");
		const served = await (await browserSummary).json();
		expect(served).toMatchObject({
			payoffDate,
			cycleStart: summary.cycleStart,
			cycleEnd: summary.cycleEnd,
		});

		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(
			card.getByRole("region", { name: "Cycle budget" }),
		).toBeVisible();
		await expect(
			card.getByRole("region", { name: "Next cycle spending" }),
		).toBeVisible();
		// Secondary detail lives in the drawer, not in the preview.
		await expect(card.getByRole("region", { name: "Cash checks" })).toHaveCount(
			0,
		);
		await expect(card.getByRole("region", { name: "Details" })).toHaveCount(0);
		await expect(card.getByTestId("cash-on-hand")).toHaveCount(0);
		await expect(card.getByText("Bills before card payoff")).toHaveCount(0);
		await expect(card.locator("details[open]")).toHaveCount(0);
		const previewAction = card.getByRole("button", {
			name: "1 transaction this cycle",
		});
		await expect(previewAction).toHaveText("1 transaction this cycle");
		await expect(card.getByRole("button", { name: /^Details ·/ })).toHaveCount(
			0,
		);

		await previewAction.click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		const transactionsTab = drawer.getByRole("tab", {
			name: /^Transactions/,
		});
		await expect(transactionsTab).toHaveAttribute("aria-selected", "true");
		await expect(transactionsTab).toHaveAccessibleName("Transactions 1");
		await expect(drawer.getByText(expectedCaption)).toBeVisible();
		await expect(
			drawer.getByRole("heading", { name: "Spending this cycle" }),
		).toBeVisible();
		await expect(drawer.getByText("Spent", { exact: true })).toBeVisible();
		await expect(
			drawer.getByText("$50.00", { exact: true }).first(),
		).toBeVisible();
		const charge = drawer.getByRole("button", {
			name: /^View Synthetic card charge /,
		});
		await expect(charge).toBeVisible();
		await charge.click();
		const inspection = page.getByRole("dialog", {
			name: "Transaction details",
			exact: true,
		});
		await expect(inspection).toBeVisible();
		// The dialog title is stable; the selected record is identified by
		// its editable header fields.
		await expect(
			inspection.getByRole("textbox", { name: "Name", exact: true }),
		).toHaveValue("Synthetic card charge");
		await expect(
			inspection.getByRole("spinbutton", { name: "Amount", exact: true }),
		).toHaveValue("50");
		await page.keyboard.press("Escape");
		await expect(inspection).toBeHidden();
		await expect(drawer).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(drawer).toBeHidden();
	} finally {
		await api.dispose();
	}
});

test("transactions wait for confirmed links without blocking the budget", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedConfirmedCashTransfer(api);
		let releaseLinks!: () => void;
		const linksReady = new Promise<void>((resolve) => {
			releaseLinks = resolve;
		});
		await page.route("**/v1/transfer-links", async (route) => {
			const response = await route.fetch();
			const body = await response.json();
			await linksReady;
			await route.fulfill({
				response,
				json: { ...body, links: [confirmedTransferLink] },
			});
		});
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.goto("/outlook?detail=safe-spending&tab=transactions");
		// The modal drawer makes the background card inert, so assert its
		// rendered state through DOM locators rather than the accessibility tree.
		const card = page.locator('[role="region"][aria-label="Safe spending"]');
		await expect(card.getByTestId("with-cash-cushion")).toBeVisible();
		const action = card.locator("button").filter({
			hasText: /transactions this cycle$/i,
		});
		await expect(action).toBeVisible();
		await expect(action).toBeEnabled();
		await expect(action).toHaveText("Transactions this cycle");
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(drawer.getByText("Loading transactions…")).toBeVisible();
		await expect(drawer.getByText("Spent", { exact: true })).toHaveCount(0);
		await expect(
			drawer.getByRole("heading", { name: "Spending this cycle" }),
		).toHaveCount(0);
		await expect(
			drawer.getByRole("heading", { name: "Cash payments this cycle" }),
		).toHaveCount(0);
		releaseLinks();
		await expect(
			drawer.getByRole("heading", { name: "Spending this cycle" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("heading", { name: "Cash payments this cycle" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", {
				name: /^View Synthetic confirmed cash payment /,
			}),
		).toBeVisible();
		const spendingTable = drawer.getByRole("table", {
			name: /Spending this cycle,/,
		});
		await expect(
			spendingTable.getByText("Synthetic confirmed cash payment"),
		).toHaveCount(0);
		await expect(action).toHaveText("2 transactions this cycle");
		await expect(
			drawer.getByRole("tab", { name: /^Transactions/ }),
		).toHaveAccessibleName("Transactions 2");
	} finally {
		api.dispose();
	}
});

test("failed transaction links keep the budget usable and retry in the drawer", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedConfirmedCashTransfer(api);
		let failLinks = true;
		let attempts = 0;
		await page.route("**/v1/transfer-links", async (route) => {
			attempts += 1;
			if (failLinks)
				await route.fulfill({
					status: 500,
					contentType: "application/json",
					body: JSON.stringify({ error: "synthetic link failure" }),
				});
			else {
				const response = await route.fetch();
				const body = await response.json();
				await route.fulfill({
					response,
					json: { ...body, links: [confirmedTransferLink] },
				});
			}
		});
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.goto("/outlook");
		const cardRegion = page.locator(
			'[role="region"][aria-label="Safe spending"]',
		);
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("with-cash-cushion")).toBeVisible();
		const action = cardRegion.locator("button").filter({
			hasText: /transactions this cycle$/i,
		});
		await expect(action).toBeVisible();
		await expect(action).toBeEnabled();
		await expect(action).toHaveText("Transactions this cycle");
		await page.goto("/outlook?detail=safe-spending&tab=transactions");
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
			drawer.getByRole("heading", { name: "Cash payments this cycle" }),
		).toHaveCount(0);
		failLinks = false;
		await alert.getByRole("button", { name: "Retry transactions" }).click();
		await expect(
			drawer.getByRole("heading", { name: "Cash payments this cycle" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", {
				name: /^View Synthetic confirmed cash payment /,
			}),
		).toBeVisible();
		await expect(action).toHaveText("2 transactions this cycle");
		expect(attempts).toBeGreaterThanOrEqual(3);
	} finally {
		api.dispose();
	}
});

test("changing included bills refreshes the allowance without changing recorded transaction counts", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api, new Date().toISOString().slice(0, 10));
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		const initialResponse = page.waitForResponse(isSummary);
		await page.goto("/outlook");
		await (await initialResponse).json();
		const card = page.getByRole("region", { name: "Safe spending" });
		const transactionAction = card.getByRole("button", {
			name: "1 transaction this cycle",
		});
		await expect(transactionAction).toBeVisible();
		const initialAllowance = await card
			.getByTestId("income-funded")
			.textContent();
		let putCount = 0;
		page.on("request", (request) => {
			if (
				new URL(request.url()).pathname === "/v1/safe-spending-settings" &&
				request.method() === "PUT"
			)
				putCount += 1;
		});

		await card.getByRole("button", { name: "Configure", exact: true }).click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		const bill = drawer.getByRole("button", {
			name: /Synthetic later bill A/,
		});
		const save = drawer.getByRole("button", { name: "Save", exact: true });
		await expect(bill).toHaveAttribute("aria-pressed", "true");
		await expect(save).toBeDisabled();
		await bill.click();
		await expect(bill).toHaveAttribute("aria-pressed", "false");
		await expect(bill.getByText("Unsaved", { exact: true })).toBeVisible();
		await expect(save).toBeEnabled();
		expect(putCount).toBe(0);

		const saved = page.waitForResponse(
			(response) =>
				new URL(response.url()).pathname === "/v1/safe-spending-settings" &&
				response.request().method() === "PUT",
		);
		const refreshed = page.waitForResponse(isSummary);
		await save.click();
		const response = await saved;
		expect(response.ok()).toBe(true);
		expect(response.request().postDataJSON().billScheduleIds).not.toContain(
			"evidence-future-a",
		);
		await refreshed;
		expect(putCount).toBe(1);
		await expect(bill.getByText("Unsaved", { exact: true })).toHaveCount(0);
		await expect(save).toBeDisabled();
		await page.keyboard.press("Escape");
		await expect(drawer).toBeHidden();
		await expect(card.getByTestId("income-funded")).not.toHaveText(
			initialAllowance!,
			{ timeout: 15_000 },
		);
		await expect(transactionAction).toHaveText("1 transaction this cycle");
	} finally {
		await api.dispose();
	}
});

test("no cash balance leaves recorded transactions visible", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api);
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.route("**/v1/safe-spending-summary", async (route) => {
			const response = await route.fetch();
			const body = await response.json();
			await route.fulfill({
				response,
				json: {
					...body,
					cashAvailable: null,
					fundingRoom: null,
					cashCushion: null,
					nextCycleDiscretionary: null,
					nextCycleIncome: null,
					reasons: ["cash-baseline-missing"],
				},
			});
		});
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("with-cash-cushion")).toHaveText(
			"Cash balance missing",
		);
		await expect(card.getByTestId("discretionary-next-cycle")).toHaveText(
			"Unavailable",
		);
		await expect(
			card.getByRole("img", { name: /^Next cycle funding: / }),
		).toHaveCount(0);
		await expect(card.getByText("Allowance uncertain")).toHaveCount(0);
		await expect(card.getByText("cash-baseline-missing")).toHaveCount(0);
		await card
			.getByRole("button", {
				name: /^(?:Transactions this cycle|\d+ transactions? this cycle)$/,
			})
			.click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(
			drawer.getByRole("heading", { name: "Spending this cycle" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", { name: /^View Synthetic card charge / }),
		).toBeVisible();
		await expect(
			drawer.getByText("$50.00", { exact: true }).first(),
		).toBeVisible();
	} finally {
		await api.dispose();
	}
});

test("a failed summary request stays retryable in the preview without data", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api);
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		let attempts = 0;
		await page.route("**/v1/safe-spending-summary", async (route) => {
			attempts += 1;
			if (attempts === 1)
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
		await expect(card.getByTestId("with-cash-cushion")).toHaveCount(0);
		const previewAction = card.getByRole("button", {
			name: /^(?:Transactions this cycle|\d+ transactions? this cycle)$/,
		});
		await expect(previewAction).toHaveCount(0);
		await card.getByRole("button", { name: "Retry evidence" }).click();
		await expect(card.getByTestId("with-cash-cushion")).toBeVisible();
		await expect(previewAction).toBeVisible();
		expect(attempts).toBeGreaterThanOrEqual(2);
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
		const payday = new Date(Date.parse(`${today}T00:00:00Z`) + 11 * 86_400_000)
			.toISOString()
			.slice(0, 10);
		await seedConfirmedBill(api, today, payday);
		const response = await api.get(`${FIXTURE_API}/v1/safe-spending-summary`);
		expect(response.ok(), await response.text()).toBe(true);
		const summary = await response.json();
		const bill = summary.bills.find(
			(row: { name: string }) => row.name === "Synthetic confirmed bill",
		);
		expect(bill).toMatchObject({ status: "paid" });
		expect(bill.transactionId).not.toBeNull();
		expect(summary.fundingRoom).not.toBeNull();
		expect(summary.incomeFunded).not.toBeNull();
		expect(summary.cashAvailable).not.toBeNull();

		await page.clock.setFixedTime(new Date(`${today}T12:00:00Z`));
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("with-cash-cushion")).not.toHaveText(
			"Unavailable",
		);
		await card
			.getByRole("button", {
				name: /^(?:Transactions this cycle|\d+ transactions? this cycle)$/,
			})
			.click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(
			drawer.getByRole("heading", { name: "Spending this cycle" }),
		).toBeVisible();
		await expect(
			drawer.getByRole("button", { name: /^View Synthetic linked payment / }),
		).toBeVisible();
		await expect(drawer.getByText("Synthetic confirmed bill")).toHaveCount(0);
	} finally {
		await api.dispose();
	}
});

test("shows a missing future checkpoint when statement amounts are unknown", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		const today = new Date().toISOString().slice(0, 10);
		const payday = new Date(Date.parse(`${today}T00:00:00Z`) + 11 * 86_400_000)
			.toISOString()
			.slice(0, 10);
		await seedFallbackNumeric(api, today, payday);
		const response = await api.get(`${FIXTURE_API}/v1/safe-spending-summary`);
		expect(response.ok(), await response.text()).toBe(true);
		const summary = await response.json();
		expect(summary.fundingRoom).toBeNull();
		expect(summary.incomeFunded).toBeNull();
		expect(summary.cashAvailable).not.toBeNull();
		expect(summary.unpaidByPayday).not.toBeNull();
		expect(summary.reasons).toContain("statement-balance-unavailable");

		await page.clock.setFixedTime(new Date(`${today}T12:00:00Z`));
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		// Unknown card payoffs withhold the cycle budget rather than showing a
		// clamped zero; recorded activity stays independently visible.
		await expect(card.getByTestId("with-cash-cushion")).toHaveText(
			"Unavailable",
		);
		await card
			.getByRole("button", {
				name: /^(?:Transactions this cycle|\d+ transactions? this cycle)$/,
			})
			.click();
		const drawer = page.getByRole("dialog", { name: "Safe spending" });
		await expect(drawer.getByText("No spending this cycle yet.")).toBeVisible();
		await expect(
			drawer.getByText("$0.00", { exact: true }).first(),
		).toBeVisible();
	} finally {
		await api.dispose();
	}
});

test("an unknown next-cycle component stays unknown without hiding the known component", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api);
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.route("**/v1/safe-spending-summary", async (route) => {
			const response = await route.fetch();
			const body = await response.json();
			await route.fulfill({
				response,
				json: {
					...body,
					nextCycleEnd: "2026-12-29",
					nextCycleIncome: 350,
					fundingRoom: null,
					nextCycleDiscretionary: null,
				},
			});
		});
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("discretionary-next-cycle")).toHaveText(
			"Unavailable",
		);
		await expect(card.getByTestId("next-cycle-income")).toHaveText("$350.00");
		await expect(card.getByTestId("next-cycle-carryover")).toHaveText(
			"Unavailable",
		);
		await expect(
			card.getByRole("img", { name: /^Next cycle funding: / }),
		).toHaveCount(0);
	} finally {
		await api.dispose();
	}
});

test("known next-cycle spending shows its funding composition", async ({
	page,
}) => {
	const api = await request.newContext();
	try {
		await seedEvidence(api);
		await page.clock.setFixedTime(new Date(`${AS_OF}T12:00:00Z`));
		await page.route("**/v1/safe-spending-summary", async (route) => {
			const response = await route.fetch();
			const body = await response.json();
			await route.fulfill({
				response,
				json: {
					...body,
					cycleReset: "2026-11-20",
					nextCycleEnd: "2026-12-19",
					nextCycleIncome: 200,
					fundingRoom: 150,
					nextCycleDiscretionary: 350,
				},
			});
		});
		await page.goto("/outlook");
		const card = page.getByRole("region", { name: "Safe spending" });
		await expect(card.getByTestId("discretionary-next-cycle")).toHaveText(
			"$350.00",
		);
		const nextCycle = card.getByRole("region", { name: "Next cycle spending" });
		await expect(nextCycle.locator("time")).toHaveText(["Nov 20", "Dec 19"]);
		await expect(nextCycle.getByTestId("next-cycle-income")).toHaveText(
			"From income · $200.00",
		);
		await expect(nextCycle.getByTestId("next-cycle-carryover")).toHaveText(
			"Cash carried forward · $150.00",
		);
		await expect(
			nextCycle.getByRole("img", {
				name: "Next cycle funding: From income $200.00. Cash carried forward $150.00.",
			}),
		).toBeVisible();
	} finally {
		await api.dispose();
	}
});
