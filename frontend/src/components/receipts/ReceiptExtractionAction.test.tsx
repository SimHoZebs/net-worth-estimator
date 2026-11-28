import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ReceiptExtractionAction } from "./ReceiptExtractionAction.tsx";

function renderAction(
	status: Parameters<typeof ReceiptExtractionAction>[0]["status"],
	disabled = false,
) {
	const onExtract = vi.fn();
	const view = render(
		<ReceiptExtractionAction
			status={status}
			disabled={disabled}
			onExtract={onExtract}
		/>,
	);
	return { ...view, onExtract };
}

describe("receipt extraction action", () => {
	it.each([
		{
			status: "unavailable",
			label: "Extract details",
			description: "Extraction is not configured. Enter the details below.",
			icon: "lucide-scan-line",
			busy: false,
			disabled: true,
		},
		{
			status: "ready",
			label: "Extract details",
			description:
				"Extraction proposes details for review. Your corrections stay separate.",
			icon: "lucide-scan-line",
			busy: false,
			disabled: false,
		},
		{
			status: "extracting",
			label: "Extracting details…",
			description: "Scanning the receipt. Your attachment is saved.",
			icon: "lucide-loader-circle",
			busy: true,
			disabled: true,
		},
		{
			status: "complete",
			label: "Extract details",
			description: "Receipt details extracted. Review them before you confirm.",
			icon: "lucide-check",
			busy: false,
			disabled: false,
		},
	] as const)(
		"renders the $status status from one contract",
		async ({ status, label, description, icon, busy, disabled }) => {
			const user = userEvent.setup();
			const { container, onExtract } = renderAction(status);
			const button = screen.getByRole("button", { name: label });
			const statusMessage = screen.getByRole("status");

			expect((button as HTMLButtonElement).disabled).toBe(disabled);
			expect(button.getAttribute("aria-busy")).toBe(String(busy));
			expect(container.querySelector(`svg.${icon}`)).not.toBeNull();
			expect(statusMessage.textContent).toBe(description);
			expect(statusMessage.classList.contains("text-success-text")).toBe(
				status === "complete",
			);

			await user.click(button);
			expect(onExtract).toHaveBeenCalledTimes(disabled ? 0 : 1);
		},
	);

	it.each(["unavailable", "ready", "complete"] as const)(
		"keeps the separate disabled gate for the %s status",
		async (status) => {
			const user = userEvent.setup();
			const { onExtract } = renderAction(status, true);
			const button = screen.getByRole("button", { name: "Extract details" });

			expect((button as HTMLButtonElement).disabled).toBe(true);
			await user.click(button);
			expect(onExtract).not.toHaveBeenCalled();
		},
	);
});
