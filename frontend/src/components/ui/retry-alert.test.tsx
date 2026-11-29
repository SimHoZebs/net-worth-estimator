import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { RetryAlert } from "./retry-alert.tsx";

describe("RetryAlert", () => {
	it("renders one named alert and invokes its retry action", async () => {
		const user = userEvent.setup();
		const onRetry = vi.fn();
		render(
			<RetryAlert
				icon
				alertLabel="Inbox"
				message="Inbox could not be loaded."
				retryLabel="Retry inbox"
				onRetry={onRetry}
			/>,
		);

		const alert = screen.getByRole("alert", { name: "Inbox" });
		expect(alert.textContent).toContain("Inbox could not be loaded.");
		await user.click(screen.getByRole("button", { name: "Retry inbox" }));
		expect(onRetry).toHaveBeenCalledOnce();
	});

	it("supports a failure notice without an action", () => {
		render(<RetryAlert message="Analysis failed." />);
		expect(screen.getByRole("alert").textContent).toContain("Analysis failed.");
		expect(screen.queryByRole("button")).toBeNull();
	});
});
