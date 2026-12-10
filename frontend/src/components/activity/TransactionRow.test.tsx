import { fireEvent, render, screen } from "@testing-library/react";
import type { ComponentProps } from "react";
import { describe, expect, it, vi } from "vitest";
import type { AccountTransaction } from "../../domain/accountActivity.ts";
import type { Transaction } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import type { TransferPeerSummary } from "./TransferLinkSection.tsx";
import { TransactionRow } from "./TransactionRow.tsx";

function occurrence(
	overrides: Partial<AccountTransaction> = {},
): AccountTransaction {
	return {
		id: "recorded-spotify",
		transactionId: "spotify",
		date: "2026-11-20",
		name: "Spotify",
		source: "historical",
		direction: "out",
		flow: "expense",
		counterparty: "External spending",
		from: "Checking",
		to: "External spending",
		amount: 12,
		requested: 12,
		shortfall: 0,
		constraint: null,
		excluded: false,
		pending: false,
		void: false,
		...overrides,
	};
}

function savedTransaction(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id: "spotify",
		name: "Spotify",
		kind: "transaction",
		amount: 12,
		amountKnown: true,
		fromId: "checking",
		toId: null,
		startDate: "2026-11-20",
		endDate: null,
		annualIncrease: 0,
		enabled: true,
		claimScheduleId: null,
		claimOccurrenceDate: null,
		postedDate: null,
		pending: false,
		void: false,
		recognizedBusinessKey: "spotify",
		...overrides,
	};
}

type RowProps = Omit<
	ComponentProps<typeof TransactionRow>,
	"transaction" | "savedTransaction" | "transfer" | "onEdit"
>;

function renderRow(
	transaction: AccountTransaction,
	saved: Transaction | null = savedTransaction(),
	transferState: {
		peer?: TransferPeerSummary | null;
		hasLink?: boolean;
		loaded?: boolean;
	} = {},
	rowProps: RowProps = {},
) {
	const onEdit = vi.fn();
	return {
		onEdit,
		...render(
			<table>
				<tbody>
					<TransactionRow
						transaction={transaction}
						savedTransaction={saved}
						transfer={
							transferState.loaded === false
								? { loaded: false }
								: {
										loaded: true,
										peer: transferState.peer ?? null,
										linked: transferState.hasLink ?? false,
									}
						}
						{...rowProps}
						onEdit={onEdit}
					/>
				</tbody>
			</table>,
		),
	};
}

describe("transaction row business logos", () => {
	it("keeps the direction arrow while loading, then shows the decorative logo", () => {
		const { container } = renderRow(occurrence());
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(icon.className).toContain("relative");
		expect(icon.className).toContain("h-8");
		expect(icon.className).toContain("min-w-8");
		expect(icon.className).toContain("rounded-full");
		expect(icon.className).toContain("bg-warning-bg");
		expect(icon.className).toContain("text-warning-text");
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(image.getAttribute("alt")).toBe("");
		expect(image.getAttribute("aria-hidden")).toBe("true");
		expect(image.style.height).toBe("16px");
		expect(image.style.width).toBe("auto");
		expect(image.className).toContain("opacity-0");
		expect(icon.querySelector("svg.lucide-arrow-up-right")).not.toBeNull();
		expect(screen.getByText("−$12.00")).toBeTruthy();

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(icon.querySelector("img")?.className).not.toContain("opacity-0");
		expect(icon.className).toContain("relative");
		expect(icon.className).toContain("h-8");
		expect(icon.className).toContain("min-w-8");
		expect(icon.className).toContain("rounded-full");
		expect(icon.className).toContain("bg-warning-bg");
		expect(icon.className).toContain("text-warning-text");
		expect(
			screen.getByRole("button", { name: "View Spotify on Nov 20, 2026" }),
		).toBeTruthy();
	});

	it("keeps the tone badge when a keyed logo loads", () => {
		const { container } = renderRow(
			occurrence({ direction: "in", flow: "income" }),
		);
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(icon.className).toContain("bg-success-bg");
		fireEvent.load(image);
		expect(container.querySelector("svg")).toBeNull();
		expect(icon.querySelector("img")?.className).not.toContain("opacity-0");
		expect(icon.className).toContain("rounded-full");
		expect(icon.className).toContain("bg-success-bg");
		expect(icon.className).toContain("text-success-text");
	});

	it("shows the logo before transfer-link data exists", () => {
		const { container } = renderRow(occurrence(), savedTransaction(), {
			loaded: false,
		});
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(icon.querySelector("svg.lucide-arrow-up-right")).not.toBeNull();
		expect(screen.getByText("−$12.00")).toBeTruthy();

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(screen.getByText("−$12.00")).toBeTruthy();
	});

	it("shows the logo on a linked leg when the peer has no name", () => {
		const { container } = renderRow(occurrence(), savedTransaction(), {
			hasLink: true,
		});
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(icon.querySelector("svg.lucide-arrow-right-left")).not.toBeNull();
		expect(icon.className).toContain("bg-accent");
		expect(screen.getByText("−$12.00")).toBeTruthy();

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(
			screen.getByRole("button", { name: "View Spotify on Nov 20, 2026" }),
		).toBeTruthy();
	});

	it("shows the logo when the linked other side has no name", () => {
		const { container } = renderRow(occurrence(), savedTransaction(), {
			peer: { peerId: "missing", peerName: null, accountName: null },
			hasLink: true,
		});
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(icon.querySelector("svg.lucide-arrow-right-left")).not.toBeNull();
		expect(icon.className).toContain("bg-accent");
		expect(screen.queryByText("To Savings")).toBeNull();

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(screen.queryByText("To Savings")).toBeNull();
	});

	it("keeps the arrow when the saved row has no recognized key", () => {
		const { container } = renderRow(
			occurrence(),
			savedTransaction({ recognizedBusinessKey: undefined }),
		);
		expect(container.querySelector("[data-transaction-icon] img")).toBeNull();
		expect(container.querySelector("svg.lucide-arrow-up-right")).not.toBeNull();
	});

	it("restores the direction arrow and keeps the signed amount after an asset failure", () => {
		const { container } = renderRow(occurrence());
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
		expect(icon.className).toContain("text-warning-text");
		expect(screen.getByText("−$12.00")).toBeTruthy();
	});

	it("shows the logo on a resolved link while the peer subtitle, tone, and signed amount stay", () => {
		const { container } = renderRow(occurrence(), savedTransaction(), {
			peer: {
				peerId: "peer",
				peerName: "Card payment",
				accountName: "Savings",
			},
			hasLink: true,
		});
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(icon.querySelector("svg.lucide-arrow-right-left")).not.toBeNull();
		expect(icon.className).toContain("bg-accent");
		expect(screen.getByText("To Savings")).toBeTruthy();
		expect(screen.getByText("−$12.00")).toBeTruthy();
		expect(
			screen.getByRole("button", {
				name: "View Spotify on Nov 20, 2026; money out to Savings",
			}),
		).toBeTruthy();

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(screen.getByText("To Savings")).toBeTruthy();
		expect(screen.getByText("−$12.00")).toBeTruthy();
	});

	it("keeps the transfer arrow for a two-sided transfer without a key", () => {
		const { container } = renderRow(
			occurrence({ flow: "transfer" }),
			savedTransaction({
				toId: "savings",
				recognizedBusinessKey: undefined,
			}),
		);
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		expect(icon.querySelector("img")).toBeNull();
		expect(icon.querySelector("svg.lucide-arrow-right-left")).not.toBeNull();
		expect(screen.getByText("−$12.00")).toBeTruthy();
	});

	it("shows the logo while ignoring stale peer and link state before the lookup loads", () => {
		const { container } = renderRow(occurrence(), savedTransaction(), {
			loaded: false,
			peer: {
				peerId: "peer",
				peerName: "Card payment",
				accountName: "Savings",
			},
			hasLink: true,
		});
		const icon = container.querySelector(
			"[data-transaction-icon]",
		) as HTMLElement;
		const image = icon.querySelector("img") as HTMLImageElement;
		expect(image.getAttribute("src")).toBe("/v1/assets/business-logos/spotify");
		expect(icon.querySelector("svg.lucide-arrow-up-right")).not.toBeNull();
		expect(screen.queryByText("To Savings")).toBeNull();

		fireEvent.load(image);
		expect(icon.querySelector("svg")).toBeNull();
		expect(screen.queryByText("To Savings")).toBeNull();
	});
});

describe("transaction row divider and action states", () => {
	it.each([
		{
			tone: "warning" as const,
			className: "[border-bottom-style:dashed]",
			labelClass: "text-warning-text",
		},
		{
			tone: "danger" as const,
			className: "border-danger-text",
			labelClass: "text-danger-text",
		},
	])(
		"renders a labeled $tone divider with an accessible action name",
		({ tone, className, labelClass }) => {
			const { container } = renderRow(
				occurrence(),
				savedTransaction(),
				{},
				{
					divider: { tone, label: "Spending limit reached" },
				},
			);
			const row = container.querySelector("tbody tr") as HTMLElement;
			const divider = container.querySelector(
				`[data-spending-divider="${tone}"]`,
			) as HTMLElement;
			expect(row.className).toContain(className);
			expect(row.className).toContain("border-b-0");
			expect(divider.textContent).toBe("Spending limit reached");
			expect(divider.querySelector(`span.${labelClass}`)).not.toBeNull();
			expect(
				screen.getByRole("button", {
					name: "View Spotify on Nov 20, 2026; Spending limit reached",
				}),
			).toBeTruthy();
		},
	);

	it("styles an unlabeled divider without a floating label", () => {
		const { container } = renderRow(
			occurrence(),
			savedTransaction(),
			{},
			{
				divider: { tone: "danger" },
			},
		);
		const row = container.querySelector("tbody tr") as HTMLElement;
		expect(row.className).toContain("border-danger-text");
		expect(row.className).not.toContain("border-b-0");
		expect(container.querySelector("[data-spending-divider]")).toBeNull();
		expect(
			screen.getByRole("button", { name: "View Spotify on Nov 20, 2026" }),
		).toBeTruthy();
	});

	it("marks a shortfall row and names the shortfall in the button", () => {
		const { container } = renderRow(
			occurrence({ shortfall: 5, requested: 17 }),
			savedTransaction(),
			{},
			{ shortfall: true, shortfallLabel: "Shortfall $5" },
		);
		const row = container.querySelector("tbody tr") as HTMLElement;
		expect(row.className).toContain("bg-warning-bg");
		expect(screen.getByText("Shortfall $5")).toBeTruthy();
		expect(
			screen.getByRole("button", {
				name: "View Spotify on Nov 20, 2026; shortfall",
			}),
		).toBeTruthy();
	});

	it("disables projected rows without a saved record", () => {
		const { onEdit } = renderRow(occurrence(), null);
		const button = screen.getByRole("button", {
			name: "View Spotify on Nov 20, 2026",
		}) as HTMLButtonElement;
		expect(button.disabled).toBe(true);
		fireEvent.click(button);
		expect(onEdit).not.toHaveBeenCalled();
	});
});

describe("transaction row allocated portions", () => {
	it("shows both numbers unsigned for spending, as the category row does", () => {
		renderRow(
			occurrence({
				amount: 60,
				requested: 60,
				spendingAmount: 60,
				allocatedAmount: 51,
			}),
		);
		expect(screen.getByText("$51.00 of $60.00")).toBeTruthy();
		expect(screen.queryByText("−$51.00 of $60.00")).toBeNull();
		expect(
			screen.getByRole("button", {
				name: /View Spotify .*\$51\.00 of \$60\.00 in this category/,
			}),
		).toBeTruthy();
	});

	it("shows both numbers negative for a refund", () => {
		renderRow(
			occurrence({
				direction: "in",
				flow: "expense",
				amount: 60,
				requested: 60,
				spendingAmount: -60,
				allocatedAmount: -10,
			}),
		);
		expect(screen.getByText("−$10.00 of −$60.00")).toBeTruthy();
		expect(
			screen.getByRole("button", {
				name: /View Spotify .*−\$10\.00 of −\$60\.00 in this category/,
			}),
		).toBeTruthy();
	});
});
