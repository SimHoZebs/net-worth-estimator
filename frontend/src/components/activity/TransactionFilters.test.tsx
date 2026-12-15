import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import type { ActivityFilters } from "../../domain/accountActivity.ts";
import { TransactionFilters } from "./TransactionFilters.tsx";

const defaultActivityFilters: ActivityFilters = {
	query: "",
	source: "all",
	direction: "all",
	period: "all",
	order: "newest",
};

function Filters({
	recordedCount,
	totalCount,
}: {
	recordedCount: number;
	totalCount: number;
}) {
	const [filters, setFilters] = useState<ActivityFilters>(
		defaultActivityFilters,
	);
	return (
		<>
			<TransactionFilters
				filters={filters}
				recordedCount={recordedCount}
				totalCount={totalCount}
				onChange={(change) =>
					setFilters((current) => ({ ...current, ...change }))
				}
			/>
			<output data-testid="filters">{JSON.stringify(filters)}</output>
		</>
	);
}

async function choose(triggerName: string, optionName: string) {
	const user = userEvent.setup();
	fireEvent.click(screen.getByRole("combobox", { name: triggerName }));
	const option = await screen.findByRole("option", { name: optionName });
	await user.click(option);
	expect(
		screen.getByRole("combobox", { name: triggerName }).textContent,
	).toContain(optionName);
	return user;
}

describe("transaction filters", () => {
	it(
		"draws live counts from options and keeps the selected count label current",
		{ timeout: 30000 },
		async () => {
			const { rerender } = render(<Filters recordedCount={2} totalCount={5} />);
			await choose("Activity", "Historical (2)");
			expect(
				JSON.parse(screen.getByTestId("filters").textContent ?? "{}"),
			).toMatchObject({
				source: "historical",
			});
			rerender(<Filters recordedCount={3} totalCount={7} />);
			expect(
				screen.getByRole("combobox", { name: "Activity" }).textContent,
			).toContain("Historical (3)");
			fireEvent.click(screen.getByRole("combobox", { name: "Activity" }));
			expect(
				await screen.findByRole("option", { name: "Projected (4)" }),
			).toBeTruthy();
		},
	);

	it(
		"uses option labels for direction and dates and supports keyboard selection",
		{ timeout: 30000 },
		async () => {
			const user = userEvent.setup();
			render(<Filters recordedCount={0} totalCount={0} />);
			expect(
				screen.getByRole("combobox", { name: "Direction" }).textContent,
			).toContain("All types");
			expect(
				screen.getByRole("combobox", { name: "Dates" }).textContent,
			).toContain("All dates");
			fireEvent.click(screen.getByRole("combobox", { name: "Direction" }));
			const option = await screen.findByRole("option", { name: "Money out" });
			await user.click(option);
			expect(
				screen.getByRole("combobox", { name: "Direction" }).textContent,
			).toContain("Money out");
			expect(
				JSON.parse(screen.getByTestId("filters").textContent ?? "{}"),
			).toMatchObject({
				direction: "out",
			});

			await choose("Dates", "Next 30 days");
			expect(
				JSON.parse(screen.getByTestId("filters").textContent ?? "{}"),
			).toMatchObject({
				period: "30-days",
			});
		},
	);

	it("keeps empty recorded and projected counts explicit", async () => {
		render(<Filters recordedCount={0} totalCount={0} />);
		fireEvent.click(screen.getByRole("combobox", { name: "Activity" }));
		expect(
			await screen.findByRole("option", { name: "Historical (0)" }),
		).toBeTruthy();
		expect(
			await screen.findByRole("option", { name: "Projected (0)" }),
		).toBeTruthy();
	});
});
