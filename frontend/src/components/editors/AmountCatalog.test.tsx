import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AmountPreset } from "../../api/contracts.ts";
import { AmountCatalog } from "./AmountCatalog.tsx";

const mocks = vi.hoisted(() => ({
	presets: undefined as AmountPreset[] | undefined,
	createPreset: vi.fn(),
	updatePreset: vi.fn(),
	deletePreset: vi.fn(),
	movePreset: vi.fn(),
}));

vi.mock("../../state/workspaceResources.ts", () => ({
	useAmountResolvers: () => ({ data: undefined }),
	useAmountPresets: (options?: { enabled?: boolean }) => ({
		data: options?.enabled === undefined ? mocks.presets : [],
	}),
	useSchedules: () => ({ data: { schedules: [] } }),
	useTransactionCatalog: () => ({ data: { items: [] } }),
}));
vi.mock("../../state/useUserScope.ts", () => ({
	useUserScope: () => ({ status: "ready" }),
	useUserReadOnly: () => false,
}));
vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: () => [],
}));
vi.mock("../../state/workspaceWrites.ts", () => ({
	createPreset: mocks.createPreset,
	updatePreset: mocks.updatePreset,
	deletePreset: mocks.deletePreset,
	movePreset: mocks.movePreset,
}));

beforeEach(() => {
	mocks.presets = undefined;
	mocks.createPreset.mockReset().mockResolvedValue(true);
	mocks.updatePreset.mockReset().mockResolvedValue(true);
	mocks.deletePreset.mockReset().mockResolvedValue(true);
	mocks.movePreset.mockReset().mockResolvedValue(true);
});

describe("amount catalog", () => {
	it("saves a custom recipe only after the builder commits its amount", async () => {
		render(<AmountCatalog />);
		const user = userEvent.setup();
		await user.click(screen.getByRole("button", { name: "New recipe" }));
		await user.type(screen.getByLabelText("Name"), "yearly-bonus");
		await user.type(screen.getByLabelText("Label"), "Yearly bonus");
		await user.clear(screen.getByLabelText("Dollars each time"));
		await user.type(screen.getByLabelText("Dollars each time"), "275");

		const save = screen.getByRole("button", { name: "Save recipe" });
		expect((save as HTMLButtonElement).disabled).toBe(true);
		expect(screen.queryByText("Amount ready to save.")).toBeNull();
		await user.click(screen.getByRole("button", { name: "Use this amount" }));
		expect(screen.getByText("Amount ready to save.")).toBeTruthy();
		expect((save as HTMLButtonElement).disabled).toBe(false);
		await user.click(save);

		await waitFor(() => expect(mocks.createPreset).toHaveBeenCalledOnce());
		expect(mocks.createPreset.mock.calls[0]![0]).toMatchObject({
			name: "yearly-bonus",
			amount: {
				resolver: "expression",
				config: { expression: "275" },
			},
		});
	});

	it("displays a saved custom recipe without editing its stored amount", async () => {
		mocks.presets = [
			{
				id: "preset-1",
				name: "yearly-bonus",
				label: "Yearly bonus",
				summary: "Same bonus each year.",
				whenUse: null,
				enabled: true,
				amount: {
					resolver: "expression",
					config: { expression: "base * 2" },
					inputs: {
						base: {
							source: "provider",
							provider: "model-value",
							arguments: { id: "salary" },
						},
					},
				},
			},
		];
		render(<AmountCatalog />);
		await userEvent
			.setup()
			.click(screen.getByRole("button", { name: "Yearly bonus" }));
		expect(screen.queryByLabelText("Dollars each time")).toBeNull();
		expect(
			screen.queryByRole("button", { name: "Use this amount" }),
		).toBeNull();
		expect(
			screen
				.getByText("Show saved data (JSON)")
				.parentElement?.querySelector("pre")?.textContent,
		).toContain('"expression": "base * 2"');
	});
});
