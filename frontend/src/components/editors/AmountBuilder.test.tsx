import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AmountTemplate } from "../../api/contracts.ts";
import { FALLBACK_TEMPLATES } from "../../domain/amountCatalog.ts";
import type { Account } from "../../domain/model.ts";
import { AmountBuilder, type AmountDraft } from "./AmountBuilder.tsx";

function account(id: string, name: string, kind: Account["kind"]): Account {
	return {
		id,
		name,
		kind,
		enabled: true,
		archived: false,
		balance: 0,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-01",
		balanceCheck: true,
		source: "manual",
		readOnly: false,
		displayBasis: "available",
		statementClosingDay: 19,
	};
}

const checking = account("checking", "Checking", "cash");
const brokerage = account("brokerage", "Brokerage", "investment");
const card = account("card", "Card", "credit_card");
const loan = account("loan", "Car loan", "debt");
const archived = { ...account("old", "Archived", "cash"), archived: true };
const grouped = {
	...account("group", "Grouped loan", "debt"),
	display: {
		name: "Grouped loan",
		interestScheduleId: "interest",
		paymentScheduleId: "payment",
		components: [
			{ accountId: "principal", role: "principal" },
			{ accountId: "interest", role: "interest" },
		],
	},
};

const mocks = vi.hoisted(() => ({
	accounts: [] as Account[],
	templates: [] as AmountTemplate[],
	schedules: {
		data: { schedules: [] as { id: string; name: string }[] },
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	},
	catalog: { data: { items: [] as { id: string; name: string }[] } },
	useSavedAccounts: vi.fn(),
	useSchedules: vi.fn(),
	useTransactionCatalog: vi.fn(),
	useAmountTemplates: vi.fn(),
}));

vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: () => {
		mocks.useSavedAccounts();
		return mocks.accounts;
	},
}));
vi.mock("../../state/workspaceResources.ts", () => ({
	useSchedules: () => {
		mocks.useSchedules();
		return mocks.schedules;
	},
	useTransactionCatalog: () => {
		mocks.useTransactionCatalog();
		return mocks.catalog;
	},
}));
vi.mock("./amountTemplates.ts", () => ({
	useAmountTemplates: () => {
		mocks.useAmountTemplates();
		return mocks.templates;
	},
}));

function ControlledBuilder({
	initialTemplateId = "fixed",
	fixedAmount,
	onCommit,
}: {
	initialTemplateId?: string;
	fixedAmount?: AmountBuilderPropsFixed;
	onCommit?: () => void;
}) {
	const [draft, setDraft] = useState<AmountDraft>({
		templateId: initialTemplateId,
		fields: {},
	});
	return (
		<AmountBuilder
			draft={draft}
			onDraftChange={setDraft}
			fixedAmount={fixedAmount}
			onCommit={onCommit}
		/>
	);
}

type AmountBuilderPropsFixed = NonNullable<
	React.ComponentProps<typeof AmountBuilder>["fixedAmount"]
>;

async function selectOption(label: string, option: string) {
	const user = userEvent.setup();
	await user.click(screen.getByLabelText(label));
	await user.click(await screen.findByRole("option", { name: option }));
}

function savedJson(): string {
	return (
		screen
			.getByText("Show saved data (JSON)")
			.parentElement?.querySelector("pre")?.textContent ?? ""
	);
}

beforeEach(() => {
	mocks.accounts = [checking, brokerage, card, loan, archived, grouped];
	mocks.templates = FALLBACK_TEMPLATES;
	mocks.schedules = {
		data: { schedules: [{ id: "salary", name: "Salary" }] },
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	};
	mocks.catalog = {
		data: { items: [{ id: "pay", name: "Card payment" }] },
	};
	for (const spy of [
		mocks.useSavedAccounts,
		mocks.useSchedules,
		mocks.useTransactionCatalog,
		mocks.useAmountTemplates,
	])
		spy.mockClear();
});

describe("AmountBuilder controlled draft and workspace data", () => {
	it("owns its workspace subscriptions", () => {
		render(<ControlledBuilder />);
		expect(mocks.useSavedAccounts).toHaveBeenCalledOnce();
		expect(mocks.useSchedules).toHaveBeenCalledOnce();
		expect(mocks.useTransactionCatalog).toHaveBeenCalledOnce();
		expect(mocks.useAmountTemplates).toHaveBeenCalledOnce();
	});

	it("commits explicitly and resets fields on template change", async () => {
		const onCommit = vi.fn();
		const user = userEvent.setup();
		render(<ControlledBuilder onCommit={onCommit} />);
		await user.clear(screen.getByLabelText("Dollars each time"));
		await user.type(screen.getByLabelText("Dollars each time"), "725");
		expect(savedJson()).toContain('"expression": "725"');
		expect(onCommit).not.toHaveBeenCalled();
		await user.click(screen.getByRole("button", { name: "Use this amount" }));
		expect(onCommit).toHaveBeenCalledWith({
			resolver: "expression",
			config: { expression: "725" },
			inputs: {},
		});

		await selectOption("What kind of amount?", "Percent of account");
		expect(
			(screen.getByLabelText("Percent (0.04 = 4%)") as HTMLInputElement).value,
		).toBe("0.04");
		expect(screen.queryByLabelText("Dollars each time")).toBeNull();
		const share = screen.getByLabelText("Percent (0.04 = 4%)");
		await user.clear(share);
		await user.type(share, "0.08");
		expect(savedJson()).toContain('"value": 0.08');

		await selectOption("What kind of amount?", "Fixed amount");
		expect(
			(screen.getByLabelText("Dollars each time") as HTMLInputElement).value,
		).toBe("500");
		expect(savedJson()).toContain('"expression": "500"');
	});

	it.each([
		[
			"account-percent",
			"Account",
			["Checking", "Brokerage"],
			["Card", "Archived", "Grouped loan"],
		],
		["investment-growth", "Balance to grow", ["Brokerage"], ["Card"]],
		["owed-balance", "Debt account", ["Card", "Car loan"], ["Checking"]],
	])(
		"filters %s account options by template",
		async (templateId, label, present, absent) => {
			render(<ControlledBuilder initialTemplateId={templateId} />);
			await userEvent
				.setup()
				.click(screen.getByRole("combobox", { name: label }));
			for (const name of present)
				expect(await screen.findByRole("option", { name })).toBeTruthy();
			for (const name of absent)
				expect(screen.queryByRole("option", { name })).toBeNull();
		},
	);

	it("offers saved schedules and transactions to the templates that use them", async () => {
		const first = render(
			<ControlledBuilder initialTemplateId="schedule-percent" />,
		);
		await userEvent
			.setup()
			.click(screen.getByRole("combobox", { name: "Based on schedule" }));
		expect(await screen.findByRole("option", { name: "Salary" })).toBeTruthy();
		first.unmount();

		render(<ControlledBuilder initialTemplateId="late-fee" />);
		await userEvent
			.setup()
			.click(screen.getByRole("combobox", { name: "Payment to check" }));
		expect(
			await screen.findByRole("option", { name: "Card payment" }),
		).toBeTruthy();
	});

	it("shows schedule loading and empty selection while data is unavailable", async () => {
		mocks.schedules = {
			...mocks.schedules,
			data: { schedules: [] },
			isPending: true,
		};
		mocks.accounts = [];
		render(<ControlledBuilder initialTemplateId="schedule-percent" />);
		expect(screen.getByRole("status").textContent).toBe("Loading schedules…");
		await userEvent.setup().click(screen.getByLabelText("Based on schedule"));
		expect(screen.queryByRole("option", { name: "Salary" })).toBeNull();
	});

	it("keeps a stored custom amount display-only while still committing it", async () => {
		const onCommit = vi.fn();
		const fixedAmount = {
			resolver: "expression" as const,
			config: { expression: "777" },
			inputs: {},
		};
		render(<ControlledBuilder fixedAmount={fixedAmount} onCommit={onCommit} />);
		expect(screen.queryByLabelText("Dollars each time")).toBeNull();
		expect(savedJson()).toContain('"expression": "777"');
		await userEvent
			.setup()
			.click(screen.getByRole("button", { name: "Use this amount" }));
		expect(onCommit).toHaveBeenCalledWith(fixedAmount);
	});
});
