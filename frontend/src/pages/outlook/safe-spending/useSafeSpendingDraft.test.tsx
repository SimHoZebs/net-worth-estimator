import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { SafeSpendingSettingsUpdate } from "@/state/useSafeSpendingSettings.ts";
import type { Account } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";

const defaults: SafeSpendingSettings = {
	cycleStartDay: 20,
	paydayDay: 30,
	savingsTarget: 0,
	accountIds: null,
	spendingAccountIds: null,
	incomeScheduleIds: [],
	transactionIds: null,
};
const checking = financialModelFixture.accounts[0]!;
const card: Account = {
	...checking,
	id: "card",
	name: "Test card",
	kind: "credit_card",
};
const accounts = [checking, card];

type DraftProps = {
	saved: SafeSpendingSettings;
	settingsMutating?: boolean;
	settingsRevision?: number;
};

function renderDraft(
	updateSettings: SafeSpendingSettingsUpdate = vi.fn(async () => {}),
	settings = defaults,
) {
	return renderHook(
		({
			saved,
			settingsMutating = false,
			settingsRevision = 0,
		}: {
			saved: SafeSpendingSettings;
			settingsMutating?: boolean;
			settingsRevision?: number;
		}) =>
			useSafeSpendingDraft({
				settings: saved,
				settingsMutating,
				settingsRevision,
				updateSettings,
				accounts,
			}),
		{ initialProps: { saved: settings } as DraftProps },
	);
}

describe("safe spending draft lifecycle", () => {
	it("adopts settings that load after a clean URL-restored modal opens", async () => {
		const { result, rerender } = renderDraft();
		expect(result.current.selections.trackedIds).toEqual(["card"]);

		rerender({ saved: { ...defaults, accountIds: [] } });
		await waitFor(() =>
			expect(result.current.selections.trackedIds).toEqual([]),
		);
		expect(result.current.dirty).toBe(false);

		act(() => result.current.selections.toggleAccount(card.id));
		expect(result.current.draft.accountIds).toEqual(["card"]);
		expect(result.current.dirty).toBe(true);
	});

	it("preserves a dirty draft when saved settings change", () => {
		const { result, rerender } = renderDraft();
		act(() => result.current.selections.toggleAccount(card.id));
		rerender({ saved: { ...defaults, accountIds: ["other-card"] } });

		expect(result.current.draft.accountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);
	});

	it("keeps the draft through an in-flight save, blocks double submits, and clears it after success", async () => {
		let finish!: () => void;
		const updateSettings = vi.fn(
			() =>
				new Promise<void>((resolve) => {
					finish = resolve;
				}),
		);
		const { result, rerender } = renderDraft(updateSettings);
		act(() => result.current.selections.toggleAccount(card.id));
		let first!: Promise<void>;
		let second!: Promise<void>;
		act(() => {
			first = result.current.save();
			second = result.current.save();
		});
		expect(updateSettings).toHaveBeenCalledTimes(1);
		expect(updateSettings).toHaveBeenCalledWith(
			expect.objectContaining({ accountIds: [] }),
			{ retry: false },
		);
		expect(result.current.saving).toBe(true);

		rerender({ saved: { ...defaults, accountIds: [] } });
		expect(result.current.dirty).toBe(true);

		await act(async () => {
			finish();
			await Promise.all([first, second]);
		});
		expect(result.current.saving).toBe(false);
		expect(result.current.dirty).toBe(false);
		expect(result.current.saveFailed).toBe(false);
	});

	it("keeps dirty values and highlights after a failed save for retry", async () => {
		const updateSettings = vi.fn(async () => {
			throw new Error("Offline");
		});
		const { result } = renderDraft(updateSettings);
		act(() => result.current.selections.toggleAccount(card.id));
		await act(async () => result.current.save());

		expect(result.current.draft.accountIds).toEqual([]);
		expect(result.current.dirtyTrackedIds.has(card.id)).toBe(true);
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);
		expect(result.current.saving).toBe(false);
	});

	it("commits an external retry before adopting a later saved snapshot", async () => {
		const updateSettings = vi.fn(async () => {
			throw new Error("Offline");
		});
		const { result, rerender } = renderDraft(updateSettings);
		act(() => result.current.selections.toggleAccount(card.id));
		await act(async () => result.current.save());

		rerender({
			saved: { ...defaults, accountIds: [] },
			settingsRevision: 0,
		});
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);

		rerender({ saved: defaults, settingsRevision: 1 });
		expect(result.current.draft.accountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);

		rerender({
			saved: { ...defaults, accountIds: [] },
			settingsRevision: 2,
			settingsMutating: true,
		});
		expect(result.current.dirty).toBe(true);

		rerender({
			saved: { ...defaults, accountIds: [] },
			settingsRevision: 3,
		});
		await waitFor(() => expect(result.current.dirty).toBe(false));
		expect(result.current.baseline.accountIds).toEqual([]);
		expect(result.current.saveFailed).toBe(false);

		rerender({
			saved: { ...defaults, accountIds: ["other-card"] },
			settingsRevision: 4,
		});
		await waitFor(() =>
			expect(result.current.baseline.accountIds).toEqual(["other-card"]),
		);
		expect(result.current.dirty).toBe(false);
	});

	it("keeps an all-cards-deselected draft dirty when recovery restores null cards", async () => {
		const updateSettings = vi.fn(async () => {
			throw new Error("Offline");
		});
		const { result, rerender } = renderDraft(updateSettings);
		act(() => result.current.selections.toggleAccount(card.id));
		expect(result.current.draft.accountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);
		await act(async () => result.current.save());

		rerender({ saved: defaults, settingsRevision: 1 });
		expect(result.current.draft.accountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);
	});

	it("keeps the dirty draft when the mutation resolves with a null scope-change result", async () => {
		const updateSettings = vi.fn(async () => null);
		const { result } = renderDraft(updateSettings);
		act(() => result.current.selections.toggleAccount(card.id));
		await act(async () => result.current.save());

		expect(result.current.draft.accountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);
		expect(result.current.saving).toBe(false);
	});
});
