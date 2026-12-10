import {
	fireEvent,
	render,
	screen,
	waitFor,
	within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Transaction } from "../../domain/model.ts";
import {
	categoryGroup,
	transactionCategoryPickerOptions,
	type AssignableCategory,
} from "../../domain/categories.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import { TransactionCategory } from "./TransactionCategory.tsx";
import { categoryIcon, categoryIcons } from "../categories/CategoryPicker.tsx";

const mocks = vi.hoisted(() => ({
	rows: null as Transaction[] | null,
	categorizeTransaction: vi.fn(),
	performSave: vi.fn(),
}));

vi.mock("../../state/savedState.ts", () => ({
	useSavedTransactions: () => mocks.rows,
}));
vi.mock("@/api/generated/endpoints.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("@/api/generated/endpoints.ts")>()),
	categorizeTransaction: mocks.categorizeTransaction,
}));
vi.mock("../../state/workspaceResources.ts", async (importOriginal) => ({
	...(await importOriginal<
		typeof import("../../state/workspaceResources.ts")
	>()),
	refreshTransactions: vi.fn(),
}));
vi.mock("../../state/workspaceWrites.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("../../state/workspaceWrites.ts")>()),
	performSave: mocks.performSave,
}));

function savedRow(overrides: Partial<Transaction> = {}): Transaction {
	return {
		...financialModelFixture.transactions[0]!,
		id: "saved",
		kind: "transaction",
		category: "FOOD_AND_DRINK_GROCERIES",
		categorySource: "bank",
		...overrides,
	};
}

function renderCategory() {
	return render(<TransactionCategory transactionId="saved" />);
}

function categoryTrigger(): HTMLButtonElement {
	return screen.getByRole("combobox", {
		name: /Category/,
	}) as HTMLButtonElement;
}

beforeEach(() => {
	mocks.rows = null;
	mocks.categorizeTransaction.mockReset();
	mocks.categorizeTransaction.mockResolvedValue(undefined);
	mocks.performSave.mockReset();
	mocks.performSave.mockImplementation(async ({ call }) => {
		await call();
		return true;
	});
});

describe("transaction category canonical metadata", () => {
	it("shows an explicit disabled loading state before canonical rows arrive", () => {
		renderCategory();
		const trigger = screen.getByRole("combobox", {
			name: /Category Loading category/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(true);
		expect(trigger.textContent).toContain("Loading category…");
		expect(trigger.textContent).not.toContain("Not categorized");
		expect(trigger.getAttribute("aria-busy")).toBe("true");
	});

	it("uses the saved row's category and source without stale prop values", async () => {
		const user = userEvent.setup();
		const { rerender } = renderCategory();
		mocks.rows = [savedRow()];
		rerender(<TransactionCategory transactionId="saved" />);
		expect(screen.getByText("Groceries")).toBeTruthy();
		expect(screen.getByText("From your bank")).toBeTruthy();

		fireEvent.click(categoryTrigger());
		await user.click(await screen.findByRole("option", { name: "Travel" }));
		await waitFor(() =>
			expect(mocks.categorizeTransaction).toHaveBeenCalledWith("saved", {
				category: "TRAVEL",
			}),
		);

		mocks.rows = [savedRow({ category: "TRAVEL", categorySource: "user" })];
		rerender(<TransactionCategory transactionId="saved" />);
		expect(screen.getByText("Travel")).toBeTruthy();
		expect(screen.getByText("Set by you")).toBeTruthy();
		fireEvent.click(screen.getByRole("button", { name: "Use automatic" }));
		await waitFor(() =>
			expect(mocks.categorizeTransaction).toHaveBeenLastCalledWith("saved", {
				category: null,
			}),
		);
	});

	it("states when the canonical row is missing after loading", () => {
		mocks.rows = [];
		renderCategory();
		const trigger = screen.getByRole("combobox", {
			name: /Category Category unavailable/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(true);
		expect(trigger.textContent).toContain("Category unavailable");
		expect(screen.queryByRole("button", { name: "Use automatic" })).toBeNull();
	});
});

describe("grouped category picker", () => {
	it("has one Lucide icon per group with leaf resolution and leaf-specific refinements", () => {
		const pickerGroupKeys = transactionCategoryPickerOptions.map((option) =>
			option.kind === "group" ? option.key : option.value,
		);
		expect(Object.keys(categoryIcons).sort()).toEqual(pickerGroupKeys.sort());

		for (const key of pickerGroupKeys) {
			expect(categoryIcon(key)).toBeTruthy();
		}

		expect(categoryIcon("FOOD_AND_DRINK")).toBe(categoryIcons.FOOD_AND_DRINK);
		expect(categoryIcon("FOOD_AND_DRINK_GROCERIES")).not.toBe(
			categoryIcon("FOOD_AND_DRINK_DINING_OUT"),
		);
		expect(categoryIcon("FOOD_AND_DRINK_GROCERIES")).not.toBe(
			categoryIcon("FOOD_AND_DRINK"),
		);
		expect(categoryIcon("TRANSPORTATION_PUBLIC_TRANSIT")).not.toBe(
			categoryIcon("TRANSPORTATION_GAS"),
		);
		expect(categoryIcon("TRANSPORTATION_GAS")).not.toBe(
			categoryIcon("TRANSPORTATION_TAXIS_AND_RIDE_SHARES"),
		);
		expect(categoryIcon("TRANSPORTATION_PARKING_AND_TOLLS")).toBe(
			categoryIcon(categoryGroup("TRANSPORTATION_PARKING_AND_TOLLS")),
		);
	});

	it("offers only assignable keys under group labels in display order", async () => {
		const user = userEvent.setup();
		mocks.rows = [savedRow()];
		renderCategory();
		fireEvent.click(categoryTrigger());

		const options = await screen.findAllByRole("option");
		const renderedNames = options.map((option) => option.textContent ?? "");
		const renderedLabels = renderedNames.sort();
		const expectedLabels = transactionCategoryPickerOptions
			.flatMap((option) =>
				option.kind === "group" ? option.options : [option],
			)
			.map((option) => option.label)
			.sort();
		expect(renderedLabels).toEqual(expectedLabels);

		const food = await screen.findByRole("group", { name: "Food" });
		expect(
			within(food).getByRole("option", { name: "Groceries" }),
		).toBeTruthy();
		expect(
			within(food).getByRole("option", { name: "Dining out" }),
		).toBeTruthy();

		const groupLabels = (await screen.findAllByRole("group"))
			.map(
				(group) =>
					group.querySelector('[data-slot="select-group-label"]')?.textContent,
			)
			.filter((label): label is string => label !== undefined);
		expect(groupLabels).toEqual([
			"Food",
			"Getting around",
			"Home",
			"Shopping",
			"Services",
			"Fun",
			"Health",
			"Personal care",
			"Government & giving",
			"Fees",
			"Money in",
			"Money out",
		]);

		for (const broadGroup of [
			"Food",
			"Getting around",
			"Money in",
			"Money out",
			"Shopping",
			"Services",
			"Fun",
			"Health",
			"Home",
		]) {
			expect(screen.queryByRole("option", { name: broadGroup })).toBeNull();
		}

		await user.keyboard("{Escape}");
	});

	it("shows an inferred broad-group hint as needing a category and saves a leaf refinement", async () => {
		const user = userEvent.setup();
		mocks.rows = [
			savedRow({ category: "FOOD_AND_DRINK", categorySource: "inferred" }),
		];
		renderCategory();

		const trigger = categoryTrigger();
		expect(trigger.textContent).toContain("Food · needs a category");
		expect(trigger.textContent).toContain("Suggested");
		expect(trigger.textContent).not.toContain("Food & drink");
		expect(trigger.textContent).toContain("Suggested");

		fireEvent.click(trigger);
		const food = await screen.findByRole("group", { name: "Food" });
		await user.click(within(food).getByRole("option", { name: "Groceries" }));

		await waitFor(() =>
			expect(mocks.categorizeTransaction).toHaveBeenCalledWith("saved", {
				category: "FOOD_AND_DRINK_GROCERIES" satisfies AssignableCategory,
			}),
		);
	});

	it("checks muted styling on the hint value", () => {
		mocks.rows = [
			savedRow({ category: "FOOD_AND_DRINK", categorySource: "inferred" }),
		];
		renderCategory();
		const hint = categoryTrigger().querySelector("span.text-muted-foreground");
		expect(hint?.textContent).toContain("Food · needs a category");
	});

	it.each(["user", "bank"] as const)(
		"never shows an inferred group hint for %s rows",
		(source) => {
			mocks.rows = [
				savedRow({ category: "FOOD_AND_DRINK", categorySource: source }),
			];
			renderCategory();
			expect(categoryTrigger().textContent).not.toContain("needs a category");
		},
	);
});
