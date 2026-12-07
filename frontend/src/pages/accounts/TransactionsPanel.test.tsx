import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { Account, Transaction } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import { TransactionsPanel } from "./TransactionsPanel.tsx";

vi.mock("../../components/activity/TransactionDetail.tsx", () => ({
	TransactionDetail: () => null,
}));

const accounts: Account[] = [
	{
		...financialModelFixture.accounts[0]!,
		id: "checking",
		name: "Checking",
	},
	{
		...financialModelFixture.accounts[1]!,
		id: "savings",
		name: "Savings",
	},
];

function transaction(
	id: string,
	overrides: Partial<Transaction> = {},
): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id,
		name: id,
		kind: "transaction",
		amount: 25,
		amountKnown: true,
		fromId: "checking",
		toId: null,
		startDate: "2026-11-20",
		endDate: null,
		annualIncrease: 0,
		enabled: true,
		readOnly: false,
		claimScheduleId: null,
		claimOccurrenceDate: null,
		postedDate: null,
		pending: false,
		void: false,
		...overrides,
	};
}

function renderPanel(
	transactions: Transaction[],
	options: { ruleCadence?: Map<string, string> } = {},
) {
	return render(
		<TransactionsPanel
			transactions={transactions}
			accounts={accounts}
			startDate="2026-11-01"
			readOnly={false}
			ruleCadence={options.ruleCadence}
		/>,
	);
}

function rowButton(name: string): HTMLElement {
	return screen.getByRole("button", { name: `View ${name} on Nov 20, 2026` });
}

describe("transactions panel business logos", () => {
	it.each([
		{
			name: "outflow",
			overrides: { fromId: "checking", toId: null },
			arrow: "lucide-arrow-up-right",
			amount: "−$25.00",
			tone: "bg-warning-bg",
			textTone: "text-warning-text",
		},
		{
			name: "inflow",
			overrides: { fromId: null, toId: "checking" },
			arrow: "lucide-arrow-down-left",
			amount: "+$25.00",
			tone: "bg-success-bg",
			textTone: "text-success-text",
		},
	])(
		"keeps the $name fallback arrow while the logo loads and adds a visible sign",
		({ overrides, arrow, amount, tone, textTone }) => {
			const { container } = renderPanel([
				transaction("Spotify", {
					...overrides,
					recognizedBusinessKey: "spotify",
				}),
			]);
			const icon = container.querySelector(
				"[data-transaction-icon]",
			) as HTMLElement;
			const image = icon.querySelector("img") as HTMLImageElement;
			expect(icon.className).toContain("h-8");
			expect(icon.className).toContain("min-w-8");
			expect(icon.className).toContain("rounded-full");
			expect(icon.className).toContain(tone);
			expect(icon.querySelector(`svg.${arrow}`)).not.toBeNull();
			expect(image.style.height).toBe("16px");
			expect(image.style.width).toBe("auto");
			expect(image.getAttribute("alt")).toBe("");
			expect(image.getAttribute("aria-hidden")).toBe("true");
			expect(screen.getByText(amount)).toBeTruthy();

			fireEvent.load(image);
			expect(icon.querySelector("svg")).toBeNull();
			expect(icon.className).toContain("h-8");
			expect(icon.className).toContain("min-w-8");
			expect(icon.className).toContain("rounded-full");
			expect(icon.className).toContain(tone);
			expect(icon.className).toContain(textTone);
			expect(screen.getByText(amount)).toBeTruthy();
		},
	);

	it("shows logos on recognized transactions while keeping the two-sided transfer arrow and schedule cadence", () => {
		const { container } = renderPanel(
			[
				transaction("transfer", {
					name: "Transfer",
					fromId: "checking",
					toId: "savings",
					amount: 40,
				}),
				transaction("linked-out", {
					name: "Linked out",
					amount: 30,
					recognizedBusinessKey: "paypal",
				}),
				transaction("linked-in", {
					name: "Linked in",
					fromId: null,
					toId: "checking",
					amount: 30,
					recognizedBusinessKey: "paypal",
				}),
				transaction("schedule", {
					name: "Schedule",
					kind: "schedule",
					amount: 50,
				}),
				transaction("unknown", {
					name: "Unknown",
					fromId: null,
					toId: "checking",
					amount: 20,
				}),
			],
			{ ruleCadence: new Map([["schedule", "Monthly"]]) },
		);
		const icons = Array.from(
			container.querySelectorAll("[data-transaction-icon]"),
		);
		const images = icons.flatMap((icon) =>
			Array.from(icon.querySelectorAll("img")),
		);
		expect(images.map((image) => image.getAttribute("src"))).toEqual([
			"/v1/assets/business-logos/paypal",
			"/v1/assets/business-logos/paypal",
		]);
		expect(
			icons.map((icon) => icon.querySelector("svg")?.classList[1]),
		).toEqual([
			"lucide-arrow-right",
			"lucide-arrow-up-right",
			"lucide-arrow-down-left",
			"lucide-arrow-up-right",
			"lucide-arrow-down-left",
		]);

		for (const image of images) fireEvent.load(image);
		expect(
			icons.map((icon) => icon.querySelector("svg")?.classList[1] ?? null),
		).toEqual([
			"lucide-arrow-right",
			null,
			null,
			"lucide-arrow-up-right",
			"lucide-arrow-down-left",
		]);
		const transferRow = rowButton("Transfer").closest("tr")!;
		expect(within(transferRow).getByText("Checking → Savings")).toBeTruthy();
		expect(within(transferRow).getByText("$40.00")).toBeTruthy();
		const linkedOutRow = rowButton("Linked out").closest("tr")!;
		expect(within(linkedOutRow).getByText("Checking")).toBeTruthy();
		expect(within(linkedOutRow).getByText("−$30.00")).toBeTruthy();
		const linkedInRow = rowButton("Linked in").closest("tr")!;
		expect(within(linkedInRow).getByText("Checking")).toBeTruthy();
		expect(within(linkedInRow).getByText("+$30.00")).toBeTruthy();
		const scheduleRow = screen
			.getByRole("button", { name: "View Schedule on Monthly" })
			.closest("tr")!;
		expect(screen.getByText("Monthly")).toBeTruthy();
		expect(within(scheduleRow).queryByText("Monthly")).toBeNull();
		expect(within(scheduleRow).getByText("$50.00")).toBeTruthy();
		expect(screen.getByText("$20.00")).toBeTruthy();
	});

	it.each([
		{ fromId: "checking", toId: null, amount: "−Varies" },
		{ fromId: null, toId: "checking", amount: "+Varies" },
	])(
		"keeps direction visible when a recognized amount is $amount",
		({ fromId, toId, amount }) => {
			renderPanel([
				transaction("Spotify", {
					fromId,
					toId,
					amountKnown: false,
					recognizedBusinessKey: "spotify",
				}),
			]);
			expect(screen.getByText(amount)).toBeTruthy();
		},
	);

	it("keeps recognized zero amounts unchanged and falls back to the arrow on asset failure", () => {
		const { container } = renderPanel([
			transaction("Zero", {
				name: "Zero",
				amount: 0,
				recognizedBusinessKey: "spotify",
			}),
		]);
		expect(screen.getByText("$0.00")).toBeTruthy();
		fireEvent.error(container.querySelector("img") as HTMLImageElement);
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		expect(icon.querySelector("img")).toBeNull();
		expect(icon.querySelector("svg.lucide-arrow-up-right")).not.toBeNull();
		expect(icon.className).toContain("h-8");
		expect(icon.className).toContain("min-w-8");
		expect(icon.className).toContain("rounded-full");
		expect(icon.className).toContain("bg-warning-bg");
		expect(screen.getByText("$0.00")).toBeTruthy();
	});
});
