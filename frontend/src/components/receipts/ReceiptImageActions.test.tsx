import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ReceiptImageActions } from "./ReceiptImageActions.tsx";

type Props = Parameters<typeof ReceiptImageActions>[0];

function renderActions(overrides: Partial<Props> = {}) {
	const onReplace = vi.fn(async () => {});
	const onDelete = vi.fn(async () => {});
	const props: Props = {
		revision: 4,
		readOnly: false,
		mutationState: "idle",
		onReplace,
		onDelete,
		...overrides,
	};
	const view = render(<ReceiptImageActions {...props} />);
	return {
		...view,
		onReplace,
		onDelete,
		rerenderActions: (next: Partial<Props> = {}) =>
			view.rerender(<ReceiptImageActions {...props} {...next} />),
	};
}

const image = new File(["receipt"], "receipt.png", { type: "image/png" });

async function openReplace(user: ReturnType<typeof userEvent.setup>) {
	await user.upload(screen.getByLabelText("Replace receipt image"), image);
	return screen.findByRole("alertdialog", { name: "Replace this receipt?" });
}

async function openDelete(user: ReturnType<typeof userEvent.setup>) {
	await user.click(screen.getByRole("button", { name: "Delete receipt" }));
	return screen.findByRole("alertdialog", { name: "Delete this receipt?" });
}

describe("receipt image actions", () => {
	it("forwards the revision captured with the image and dismisses after replacement", async () => {
		const user = userEvent.setup();
		const { onReplace, onDelete, rerenderActions } = renderActions();
		const dialog = await openReplace(user);

		rerenderActions({ revision: 9 });
		expect(onReplace).not.toHaveBeenCalled();
		await user.click(
			within(dialog).getByRole("button", { name: "Replace receipt" }),
		);

		await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
		expect(onReplace).toHaveBeenCalledExactlyOnceWith(image, 4);
		expect(onDelete).not.toHaveBeenCalled();
	});

	it("deletes once and dismisses after the operation succeeds", async () => {
		const user = userEvent.setup();
		const { onReplace, onDelete } = renderActions();
		const dialog = await openDelete(user);

		await user.click(
			within(dialog).getByRole("button", { name: "Delete receipt" }),
		);

		await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
		expect(onDelete).toHaveBeenCalledTimes(1);
		expect(onReplace).not.toHaveBeenCalled();
	});

	it.each([
		["replace", "Replacing receipt…"],
		["delete", "Deleting receipt…"],
		["other", "Updating receipt…"],
	] as const)(
		"derives disabled controls and the %s label from one mutation state",
		async (mutationState, label) => {
			const user = userEvent.setup();
			const { onReplace, onDelete, rerenderActions } = renderActions({
				mutationState,
			});
			const replace = screen.getByRole("button", { name: "Replace image" });
			const remove = screen.getByRole("button", { name: "Delete receipt" });
			const picker = screen.getByLabelText("Replace receipt image");

			expect((replace as HTMLButtonElement).disabled).toBe(true);
			expect((remove as HTMLButtonElement).disabled).toBe(true);
			expect((picker as HTMLInputElement).disabled).toBe(true);
			await user.click(replace);
			await user.click(remove);
			expect(screen.queryByRole("alertdialog")).toBeNull();

			rerenderActions({ mutationState: "idle" });
			const dialog = await openReplace(user);
			rerenderActions({ mutationState });
			const action = within(dialog).getByRole("button", { name: label });
			const cancel = within(dialog).getByRole("button", {
				name: "Keep receipt",
			});

			expect((action as HTMLButtonElement).disabled).toBe(true);
			expect((cancel as HTMLButtonElement).disabled).toBe(true);
			await user.click(action);
			await user.keyboard("{Escape}");
			expect(screen.getByRole("alertdialog")).not.toBeNull();
			expect(onReplace).not.toHaveBeenCalled();
			expect(onDelete).not.toHaveBeenCalled();
		},
	);

	it.each(["replace", "delete"] as const)(
		"dismisses an idle %s confirmation without changing the receipt",
		async (kind) => {
			const user = userEvent.setup();
			const { onReplace, onDelete } = renderActions();
			const dialog =
				kind === "replace" ? await openReplace(user) : await openDelete(user);

			await user.click(
				within(dialog).getByRole("button", { name: "Keep receipt" }),
			);

			await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
			expect(onReplace).not.toHaveBeenCalled();
			expect(onDelete).not.toHaveBeenCalled();
		},
	);

	it("keeps a failed replacement open with its error and allows a retry", async () => {
		const user = userEvent.setup();
		const { onReplace } = renderActions();
		onReplace
			.mockRejectedValueOnce(new Error("The image is too large."))
			.mockResolvedValueOnce(undefined);
		const dialog = await openReplace(user);
		const action = within(dialog).getByRole("button", {
			name: "Replace receipt",
		});

		await user.click(action);
		expect(await screen.findByText("The image is too large.")).not.toBeNull();
		expect(screen.getByRole("alertdialog")).not.toBeNull();
		expect((action as HTMLButtonElement).disabled).toBe(false);

		await user.click(action);
		await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
		expect(onReplace).toHaveBeenCalledTimes(2);
	});

	it("keeps a failed deletion open with the fallback error", async () => {
		const user = userEvent.setup();
		const { onDelete } = renderActions();
		onDelete.mockRejectedValue("offline");
		const dialog = await openDelete(user);

		await user.click(
			within(dialog).getByRole("button", { name: "Delete receipt" }),
		);

		expect(
			await screen.findByText("The receipt could not be changed."),
		).not.toBeNull();
		expect(screen.getByRole("alertdialog")).not.toBeNull();
		expect(onDelete).toHaveBeenCalledTimes(1);
	});

	it("renders no image actions for a read-only receipt", () => {
		const { container, onReplace, onDelete } = renderActions({
			readOnly: true,
		});

		expect(container.innerHTML).toBe("");
		expect(screen.queryByLabelText("Replace receipt image")).toBeNull();
		expect(onReplace).not.toHaveBeenCalled();
		expect(onDelete).not.toHaveBeenCalled();
	});
});
