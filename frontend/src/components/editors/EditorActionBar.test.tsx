import { createRef } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { EditorActionBar } from "./EditorActionBar.tsx";

describe("EditorActionBar", () => {
	it("renders Cancel and the save label, and cancels through the host guard", async () => {
		const user = userEvent.setup();
		const onCancel = vi.fn();
		render(<EditorActionBar onCancel={onCancel} saveLabel="Add transaction" />);
		const cancel = screen.getByRole("button", { name: "Cancel" });
		expect(cancel.getAttribute("type")).toBe("button");
		const save = screen.getByRole("button", { name: "Add transaction" });
		expect(save.getAttribute("type")).toBe("submit");
		expect((save as HTMLButtonElement).disabled).toBe(false);
		await user.click(cancel);
		expect(onCancel).toHaveBeenCalledTimes(1);
	});

	it("uses the outline Cancel variant on an opaque bar surface", () => {
		render(<EditorActionBar onCancel={vi.fn()} saveLabel="Save changes" />);
		const bar = document.querySelector("[data-editor-action-bar]");
		if (!(bar instanceof HTMLElement))
			throw new Error("action bar did not render");
		expect(bar.classList.contains("bg-popover")).toBe(true);
		expect(bar.classList.contains("border-t")).toBe(true);
		const cancel = screen.getByRole("button", { name: "Cancel" });
		expect(cancel.className).toContain("border-border");
		expect(cancel.className).not.toContain("bg-secondary");
	});

	it("shows the pending label and disables Save while saving", async () => {
		const user = userEvent.setup();
		const onCancel = vi.fn();
		const { rerender } = render(
			<EditorActionBar onCancel={onCancel} saveLabel="Save changes" />,
		);
		rerender(
			<EditorActionBar onCancel={onCancel} saveLabel="Save changes" saving />,
		);
		const save = screen.getByRole("button", { name: "Saving…" });
		expect((save as HTMLButtonElement).disabled).toBe(true);
		await user.click(screen.getByRole("button", { name: "Cancel" }));
		expect(onCancel).toHaveBeenCalledTimes(1);
	});

	it("honours a custom pending label and the host disabled reason", () => {
		render(
			<EditorActionBar
				onCancel={vi.fn()}
				saveLabel="Add account"
				pendingLabel="Adding…"
				saveDisabled
			/>,
		);
		expect(
			(screen.getByRole("button", { name: "Add account" }) as HTMLButtonElement)
				.disabled,
		).toBe(true);
	});

	it("submits through the host form and exposes the Save button ref", () => {
		const saveButtonRef = createRef<HTMLButtonElement>();
		const { container } = render(
			<form id="editor-form">
				<EditorActionBar
					onCancel={vi.fn()}
					saveLabel="Save account"
					form="editor-form"
					saveButtonRef={saveButtonRef}
				/>
			</form>,
		);
		const save = screen.getByRole("button", { name: "Save account" });
		expect(save.getAttribute("form")).toBe("editor-form");
		expect(saveButtonRef.current).toBe(save);
		expect(container.querySelector("[data-editor-action-bar]")).toBe(
			save.closest("[data-editor-action-bar]"),
		);
	});

	it("keeps an optional leading group beside the right-aligned actions", () => {
		render(
			<EditorActionBar
				onCancel={vi.fn()}
				saveLabel="Save changes"
				leading={<span>Sharing status</span>}
			/>,
		);
		const bar = document.querySelector("[data-editor-action-bar]");
		if (!(bar instanceof HTMLElement))
			throw new Error("action bar did not render");
		expect(bar.textContent).toContain("Sharing status");
		const actions = screen
			.getByRole("button", { name: "Cancel" })
			.closest("div");
		expect(actions?.className).toContain("ml-auto");
	});

	it("passes host attributes and surface choice through to the bar", () => {
		render(
			<EditorActionBar
				onCancel={vi.fn()}
				saveLabel="Save changes"
				data-account-action-bar
				surface="page"
				className="sm:p-0"
			/>,
		);
		const bar = document.querySelector("[data-account-action-bar]");
		if (!(bar instanceof HTMLElement))
			throw new Error("account action bar did not render");
		expect(bar.classList.contains("bg-background")).toBe(true);
		expect(bar.classList.contains("bg-popover")).toBe(false);
		expect(bar.classList.contains("sm:p-0")).toBe(true);
	});
});
