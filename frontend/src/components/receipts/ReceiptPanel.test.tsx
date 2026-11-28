import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Receipt } from "@/api/generated/model/receipt.ts";
import type { Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { ReceiptPanel } from "./ReceiptPanel.tsx";

const mocks = vi.hoisted(() => ({
	transactionId: "",
	useReceipts: vi.fn(),
	useReceiptActions: vi.fn(),
	collection: {
		data: undefined as
			| { receipts: Receipt[]; extractionAvailable: boolean }
			| undefined,
		isPending: false,
		error: null,
		refetch: vi.fn(),
	},
	actions: {
		attach: { isPending: false, mutateAsync: vi.fn() },
		review: { isPending: false, mutateAsync: vi.fn() },
		replace: { isPending: false, mutateAsync: vi.fn() },
		remove: { isPending: false, mutateAsync: vi.fn() },
		extract: { isPending: false, mutate: vi.fn(), reset: vi.fn() },
	},
}));

vi.mock("@/state/receipts.ts", () => ({
	useReceipts: mocks.useReceipts,
	useReceiptActions: mocks.useReceiptActions,
}));
vi.mock("@/state/useUserScope.ts", () => ({
	useUserScope: () => ({
		status: "ready",
		key: "test-scope",
		apiBaseUrl: "",
		resource: { id: "users/test", permissions: [] },
		subject: null,
	}),
}));
vi.mock("@/state/workspaceResources.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("@/state/workspaceResources.ts")>()),
	useServerStatus: () => ({ data: { readOnly: false } }),
}));
vi.mock("./ReceiptReviewDialog.tsx", () => ({
	ReceiptReviewDialog: ({ id }: { id: string }) => {
		const actions = mocks.useReceiptActions(mocks.transactionId);
		return (
			<div role="dialog" aria-label="Receipt details">
				<button
					type="button"
					onClick={() => void actions.review.mutateAsync(id)}
				>
					Review details
				</button>
				<button
					type="button"
					onClick={() => void actions.replace.mutateAsync(id)}
				>
					Replace image
				</button>
				<button
					type="button"
					onClick={() => void actions.remove.mutateAsync(id)}
				>
					Delete receipt
				</button>
			</div>
		);
	},
}));

const transaction: Transaction = {
	...financialModelFixture.transactions[0]!,
	id: "saved-transaction",
	fromId: "checking",
	toId: null,
	pending: false,
	void: false,
};

const receipt: Receipt = {
	id: "receipt-1",
	transactionId: transaction.id,
	createdAt: "2026-11-20T00:00:00Z",
	digest: "digest",
	filename: "store.png",
	mediaType: "image/png",
	revision: 1,
	size: 1024,
	stale: false,
	status: "ready",
	transactionFingerprint: "fingerprint",
};

beforeEach(() => {
	mocks.transactionId = transaction.id;
	mocks.collection = {
		data: { receipts: [receipt], extractionAvailable: false },
		isPending: false,
		error: null,
		refetch: vi.fn(),
	};
	mocks.useReceipts.mockReset();
	mocks.useReceipts.mockReturnValue(mocks.collection);
	mocks.useReceiptActions.mockReset();
	mocks.useReceiptActions.mockReturnValue(mocks.actions);
	for (const action of [
		mocks.actions.attach,
		mocks.actions.review,
		mocks.actions.replace,
		mocks.actions.remove,
	]) {
		action.mutateAsync.mockReset();
		action.mutateAsync.mockResolvedValue(undefined);
	}
});

describe("receipt panel transaction identity", () => {
	it("routes upload, review, replace, and delete through the supplied transaction", async () => {
		mocks.actions.attach.mutateAsync.mockResolvedValue({ receipt });
		render(<ReceiptPanel transaction={transaction} readOnly={false} />);

		expect(mocks.useReceipts).toHaveBeenCalledWith(transaction.id, true);
		expect(mocks.useReceiptActions).toHaveBeenCalledWith(transaction.id);

		const image = new File(["image"], "upload.png", { type: "image/png" });
		fireEvent.change(screen.getByLabelText("Upload receipt image"), {
			target: { files: [image] },
		});
		await waitFor(() =>
			expect(mocks.actions.attach.mutateAsync).toHaveBeenCalledWith(image),
		);

		fireEvent.click(
			screen.getByRole("button", { name: "Review receipt store.png" }),
		);
		const dialog = screen.getByRole("dialog", { name: "Receipt details" });
		fireEvent.click(screen.getByRole("button", { name: "Review details" }));
		fireEvent.click(screen.getByRole("button", { name: "Replace image" }));
		fireEvent.click(screen.getByRole("button", { name: "Delete receipt" }));

		expect(mocks.actions.review.mutateAsync).toHaveBeenCalledWith(receipt.id);
		expect(mocks.actions.replace.mutateAsync).toHaveBeenCalledWith(receipt.id);
		expect(mocks.actions.remove.mutateAsync).toHaveBeenCalledWith(receipt.id);
		expect(dialog).toBeTruthy();
		expect(
			mocks.useReceiptActions.mock.calls.every(
				([transactionId]) => transactionId === transaction.id,
			),
		).toBe(true);
	});
});
