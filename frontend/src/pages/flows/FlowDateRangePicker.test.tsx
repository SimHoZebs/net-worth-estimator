import { fireEvent, render, screen } from "@testing-library/react";
import type { DateRange } from "react-day-picker";
import { describe, expect, it, vi } from "vitest";
import { FlowDateRangePicker } from "./FlowDateRangePicker.tsx";

vi.mock("../../state/useMediaQuery.ts", () => ({
	useMediaQuery: () => false,
	viewportQueries: { belowSm: "(max-width: 639px)" },
}));
vi.mock("@/components/ui/calendar.tsx", () => ({
	Calendar: ({
		onSelect,
	}: {
		onSelect: (range: DateRange | undefined) => void;
	}) => (
		<button
			type="button"
			onClick={() =>
				onSelect({
					from: new Date(2026, 2, 20, 12),
					to: new Date(2026, 2, 10, 12),
				})
			}
		>
			Choose inverted dates
		</button>
	),
}));

describe("FlowDateRangePicker", () => {
	it("applies a preset as one controlled FlowWindow", () => {
		vi.useFakeTimers({ toFake: ["Date"] });
		vi.setSystemTime(new Date("2026-03-15T12:00:00Z"));
		const onApply = vi.fn();
		render(
			<FlowDateRangePicker
				value={{ startDate: "2026-01-01", endDate: "2026-01-31" }}
				onApply={onApply}
			/>,
		);

		fireEvent.click(screen.getByRole("button", { name: /^Date range: / }));
		fireEvent.click(screen.getByRole("button", { name: "Last month" }));

		expect(onApply).toHaveBeenCalledWith({
			startDate: "2026-02-01",
			endDate: "2026-02-28",
		});
		vi.useRealTimers();
	});

	it("normalizes a custom draft before applying the controlled window", () => {
		const onApply = vi.fn();
		render(
			<FlowDateRangePicker
				value={{ startDate: "2026-01-01", endDate: "2026-01-31" }}
				onApply={onApply}
			/>,
		);

		fireEvent.click(screen.getByRole("button", { name: /^Date range: / }));
		fireEvent.click(
			screen.getByRole("button", { name: "Choose inverted dates" }),
		);
		fireEvent.click(screen.getByRole("button", { name: "Apply" }));

		expect(onApply).toHaveBeenCalledWith({
			startDate: "2026-03-10",
			endDate: "2026-03-20",
		});
	});
});
