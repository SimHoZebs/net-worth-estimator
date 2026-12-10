import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Account } from "../../domain/model.ts";
import { waitForDialogInteractive } from "../../mocks/testScope.tsx";
import { AccountEditor } from "./AccountEditor.tsx";

function account(
	id: string,
	name: string,
	kind: Account["kind"],
	overrides: Partial<Account> = {},
): Account {
	return {
		id,
		name,
		kind,
		enabled: true,
		archived: false,
		balance: 100,
		minBalance: 0,
		maxBalance: null,
		color: null,
		observedOn: "2026-01-01",
		balanceCheck: true,
		source: "manual",
		readOnly: false,
		displayBasis: "available",
		statementClosingDay: 19,
		...overrides,
	};
}

const checking = account("checking", "Checking", "cash");
const debt = account("loan", "Car loan", "debt", { balance: -12000 });

const mocks = vi.hoisted(() => ({
	saveOk: true,
	accounts: [] as Account[],
	schedules: {
		data: { schedules: [] as unknown[] },
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	},
	createAccount: vi.fn(),
	updateAccount: vi.fn(),
	createLoan: vi.fn(),
	updateLoan: vi.fn(),
	performSave: vi.fn(),
}));

vi.mock("@/api/generated/endpoints.ts", async (importOriginal) => ({
	...(await importOriginal<typeof import("@/api/generated/endpoints.ts")>()),
	createAccount: mocks.createAccount,
	updateAccount: mocks.updateAccount,
	createLoan: mocks.createLoan,
	updateLoan: mocks.updateLoan,
}));
vi.mock("../../state/workspaceWrites.ts", () => ({
	performSave: mocks.performSave,
}));
vi.mock("../../state/workspaceResources.ts", () => ({
	getAccountBalances: () => ({
		accounts: mocks.accounts,
		asOf: "2026-01-01",
		revision: null,
	}),
	refreshAccounts: vi.fn(),
	refreshTransactions: vi.fn(),
	useSchedules: () => mocks.schedules,
}));
vi.mock("../../state/savedState.ts", () => ({
	useSavedAccounts: () => mocks.accounts,
}));

function renderEditor(item: Account | null = checking) {
	const onSaved = vi.fn();
	const onClose = vi.fn();
	const rendered = render(
		<AccountEditor item={item} onSaved={onSaved} onClose={onClose} />,
	);
	return { ...rendered, onSaved, onClose };
}

function saveButton() {
	return screen.getByRole("button", { name: /^(Save|Add) account|Saving…$/ });
}

async function selectOption(label: string, option: string) {
	const user = userEvent.setup();
	await user.click(screen.getByLabelText(label));
	await user.click(await screen.findByRole("option", { name: option }));
}

beforeEach(() => {
	mocks.saveOk = true;
	mocks.accounts = [checking];
	mocks.schedules = {
		data: { schedules: [] },
		isPending: false,
		isError: false,
		refetch: vi.fn(),
	};
	for (const api of [
		mocks.createAccount,
		mocks.updateAccount,
		mocks.createLoan,
		mocks.updateLoan,
	]) {
		api.mockReset().mockResolvedValue({ data: { saved: true } });
	}
	mocks.performSave
		.mockReset()
		.mockImplementation(async ({ call }: { call: () => Promise<unknown> }) => {
			// Snapshot the armed outcome when the save starts, not when the
			// call settles, so a later flag flip cannot change this request.
			const ok = mocks.saveOk;
			await call();
			return ok;
		});
});

describe("AccountEditor shared detail state", () => {
	it(
		"tracks ordinary dirty state, guards discard, and keeps failed saves retryable",
		{ timeout: 30000 },
		async () => {
			const editor = renderEditor();
			const user = userEvent.setup();
			expect((saveButton() as HTMLButtonElement).disabled).toBe(true);

			await user.clear(screen.getByLabelText("Balance"));
			await user.type(screen.getByLabelText("Balance"), "150");
			expect((saveButton() as HTMLButtonElement).disabled).toBe(false);

			await user.click(screen.getByRole("button", { name: "Cancel" }));
			expect(
				await screen.findByRole("alertdialog", { name: "Discard changes?" }),
			).toBeTruthy();
			await user.click(
				screen.getByRole("button", { name: "Continue editing" }),
			);
			expect(editor.onClose).not.toHaveBeenCalled();

			mocks.saveOk = false;
			// The discard confirmation unmounts on Base UI's exit transition;
			// click Save only once teardown has fully settled — portal gone
			// from the DOM and Save enabled again — instead of racing the
			// exit, and budget the async save for suite-parallel load. A
			// click landing mid-teardown can be swallowed without sending
			// the save request, which the updateAccount assertion below
			// distinguishes from a rendered save failure. The alert portal
			// leaving the DOM is not the last step: Base UI restores the
			// outer dialog's inert marking in a later flush, so also wait
			// for the dialog content to be interactive again.
			await waitFor(
				() => {
					expect(screen.queryByRole("alertdialog")).toBeNull();
					expect(
						document.querySelector('[data-slot="alert-dialog-portal"]'),
					).toBeNull();
					expect((saveButton() as HTMLButtonElement).disabled).toBe(false);
				},
				{
					timeout: 10000,
				},
			);
			await waitForDialogInteractive();
			await user.click(saveButton());
			await waitFor(
				() => expect(mocks.updateAccount).toHaveBeenCalledTimes(1),
				{ timeout: 10000 },
			);
			expect(
				await screen.findByText(
					"The account could not be saved.",
					{},
					{ timeout: 10000 },
				),
			).toBeTruthy();
			expect((saveButton() as HTMLButtonElement).disabled).toBe(false);
			expect(editor.onSaved).not.toHaveBeenCalled();

			mocks.saveOk = true;
			await user.click(saveButton());
			await waitFor(() => expect(editor.onSaved).toHaveBeenCalledOnce(), {
				timeout: 10000,
			});
			expect(mocks.updateAccount).toHaveBeenCalledTimes(2);
		},
	);

	it("submits the detail form from an external submit event", async () => {
		const editor = renderEditor();
		const form = document.querySelector("form");
		if (!form) throw new Error("account form did not render");
		fireEvent.submit(form);
		await waitFor(() => expect(editor.onSaved).toHaveBeenCalledOnce());
		expect(mocks.updateAccount).toHaveBeenCalledOnce();
	});

	it("blocks loan saving until terms load, then tracks detail changes", async () => {
		mocks.schedules.isPending = true;
		const editor = renderEditor(debt);
		expect(screen.getByRole("status").textContent).toBe("Loading loan terms…");
		expect((saveButton() as HTMLButtonElement).disabled).toBe(true);

		mocks.schedules.isPending = false;
		editor.rerender(
			<AccountEditor
				item={debt}
				onSaved={editor.onSaved}
				onClose={editor.onClose}
			/>,
		);
		const principal = await screen.findByLabelText("Principal");
		expect((principal as HTMLInputElement).value).toBe("12000");
		expect((saveButton() as HTMLButtonElement).disabled).toBe(true);

		const user = userEvent.setup();
		await user.clear(principal);
		await user.type(principal, "13000");
		expect((saveButton() as HTMLButtonElement).disabled).toBe(false);
		await user.click(saveButton());
		await waitFor(() => expect(editor.onSaved).toHaveBeenCalledOnce());
		expect(mocks.updateLoan).toHaveBeenCalledOnce();
	});

	it("resets detail state when switching account type", async () => {
		renderEditor();
		const user = userEvent.setup();
		await user.clear(screen.getByLabelText("Balance"));
		await user.type(screen.getByLabelText("Balance"), "150");
		expect((saveButton() as HTMLButtonElement).disabled).toBe(false);

		await selectOption("Account type", "Debt");
		await screen.findByLabelText("Principal");
		expect((saveButton() as HTMLButtonElement).disabled).toBe(false);

		await selectOption("Account type", "Cash & savings");
		expect(screen.getByLabelText("Balance")).toBeTruthy();
		expect((saveButton() as HTMLButtonElement).disabled).toBe(true);
	});

	it("keeps read-only accounts locked", () => {
		renderEditor(
			account("synced", "Synced", "credit_card", { readOnly: true }),
		);
		expect(
			screen.getByText("Bank-synced accounts cannot be edited here."),
		).toBeTruthy();
		expect(
			(screen.getByLabelText("Balance") as HTMLInputElement).disabled,
		).toBe(true);
		expect((saveButton() as HTMLButtonElement).disabled).toBe(true);
	});
});
