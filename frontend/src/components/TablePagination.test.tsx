import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { TablePagination } from "./TablePagination.tsx";

describe("transaction table pagination", () => {
	it("states an empty range and disables both boundaries", () => {
		const onPage = vi.fn();
		render(
			<TablePagination
				page={0}
				pageCount={1}
				total={0}
				pageSize={10}
				onPage={onPage}
			/>,
		);
		expect(screen.getByRole("status").textContent).toBe("No transactions");
		const previous = screen.getByRole("button", {
			name: "Previous transaction page",
		}) as HTMLButtonElement;
		const next = screen.getByRole("button", {
			name: "Next transaction page",
		}) as HTMLButtonElement;
		expect(previous.disabled).toBe(true);
		expect(next.disabled).toBe(true);
		expect(screen.getByText("1 / 1")).toBeTruthy();
		fireEvent.click(previous);
		fireEvent.click(next);
		expect(onPage).not.toHaveBeenCalled();
	});

	it("shows one page without range arithmetic errors", () => {
		render(
			<TablePagination
				page={0}
				pageCount={1}
				total={1}
				pageSize={10}
				onPage={vi.fn()}
			/>,
		);
		expect(screen.getByRole("status").textContent).toBe(
			"Showing 1–1 of 1 transactions",
		);
	});

	it("clamps an out-of-range page and reports the visible range", () => {
		const onPage = vi.fn();
		render(
			<TablePagination
				page={9}
				pageCount={3}
				total={25}
				pageSize={10}
				onPage={onPage}
			/>,
		);
		expect(screen.getByRole("status").textContent).toBe(
			"Showing 21–25 of 25 transactions",
		);
		expect(screen.getByText("3 / 3")).toBeTruthy();
		fireEvent.click(
			screen.getByRole("button", { name: "Previous transaction page" }),
		);
		expect(onPage).toHaveBeenCalledWith(1);
	});

	it("moves between pages with transaction-specific button names", () => {
		const onPage = vi.fn();
		render(
			<TablePagination
				page={0}
				pageCount={3}
				total={25}
				pageSize={10}
				onPage={onPage}
			/>,
		);
		const previous = screen.getByRole("button", {
			name: "Previous transaction page",
		}) as HTMLButtonElement;
		expect(previous.disabled).toBe(true);
		fireEvent.click(
			screen.getByRole("button", { name: "Next transaction page" }),
		);
		expect(onPage).toHaveBeenCalledWith(1);
	});
});
