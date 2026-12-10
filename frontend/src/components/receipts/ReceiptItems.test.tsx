import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { emptyReceiptItem, type ReceiptItemDraft } from "@/domain/receipt.ts";
import { ReceiptItems } from "./ReceiptItems.tsx";

function renderItems(items: ReceiptItemDraft[], disabled = false) {
	const onChange = vi.fn();
	render(
		<ReceiptItems items={items} disabled={disabled} onChange={onChange} />,
	);
	return onChange;
}

describe("receipt item category picker", () => {
	it("offers grouped assignable categories and no category, updating only the draft", async () => {
		const user = userEvent.setup();
		const onChange = renderItems([
			{ ...emptyReceiptItem(), description: "Apples" },
		]);

		const trigger = screen.getByRole("combobox", {
			name: /^Category No category$/,
		});
		expect(trigger.textContent).toContain("No category");

		fireEvent.click(trigger);
		const food = await screen.findByRole("group", { name: "Food" });
		expect(
			within(food).getByRole("option", { name: "Groceries" }),
		).toBeTruthy();
		expect(screen.getByRole("option", { name: "No category" })).toBeTruthy();
		expect(screen.queryByRole("option", { name: "Food" })).toBeNull();

		await user.click(within(food).getByRole("option", { name: "Groceries" }));
		expect(onChange).toHaveBeenCalledWith([
			expect.objectContaining({
				category: "FOOD_AND_DRINK_GROCERIES",
			}),
		]);
	});

	it("clears back to no category and shows a saved assignable label", async () => {
		const user = userEvent.setup();
		const onChange = renderItems([
			{
				...emptyReceiptItem(),
				description: "Apples",
				category: "FOOD_AND_DRINK_GROCERIES",
			},
		]);

		const trigger = screen.getByRole("combobox", {
			name: /^Category Groceries$/,
		});
		expect(trigger.textContent).toContain("Groceries");

		fireEvent.click(trigger);
		await user.click(
			await screen.findByRole("option", { name: "No category" }),
		);
		expect(onChange).toHaveBeenCalledWith([
			expect.objectContaining({ category: "" }),
		]);
	});

	it("disables the picker with the draft", () => {
		renderItems([{ ...emptyReceiptItem(), description: "Apples" }], true);
		const trigger = screen.getByRole("combobox", {
			name: /^Category No category$/,
		}) as HTMLButtonElement;
		expect(trigger.disabled).toBe(true);
	});
});
