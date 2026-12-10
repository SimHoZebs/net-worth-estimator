import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { SafeSpendingSettingsUpdate } from "@/state/useSafeSpendingSettings.ts";
import type { Account } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import { useSafeSpendingDraft } from "./useSafeSpendingDraft.ts";

const defaults = defaultSafeSpendingSettings;

type DraftProps = {
	saved: SafeSpendingSettings;
};

function renderDraft(
	updateSettings: SafeSpendingSettingsUpdate = vi.fn(async () => {}),
	settings = defaults,
) {
	return renderHook(
		({ saved }: { saved: SafeSpendingSettings }) =>
			useSafeSpendingDraft({
				settings: saved,
				updateSettings,
				accounts: [],
				schedules: [],
				automatic: {
					cards: [],
					cash: [],
					bills: [],
					income: [],
					candidateBills: [],
					candidateIncome: [],
				},
			}),
		{ initialProps: { saved: settings } as DraftProps },
	);
}

describe("safe spending draft lifecycle", () => {
	it("adopts settings that load after a clean URL-restored modal opens", async () => {
		const { result, rerender } = renderDraft();
		expect(result.current.numericInputs.cardPayoffDay).toBe("30");

		rerender({
			saved: {
				...defaults,
				cardPayoffDay: 15,
				savingsTarget: 250,
			},
		});

		await waitFor(() => {
			expect(result.current.numericInputs).toEqual({
				cardPayoffDay: "15",
				savingsTarget: "250",
			});
		});
		expect(result.current.dirty).toBe(false);

		act(() => result.current.setNumericValue("savingsTarget", "300"));
		expect(result.current.numericInputs).toEqual({
			cardPayoffDay: "15",
			savingsTarget: "300",
		});
		expect(result.current.dirtyNumericFields).toEqual({
			cardPayoffDay: false,
			savingsTarget: true,
		});
	});

	it("preserves a dirty draft when saved settings change", () => {
		const { result, rerender } = renderDraft();
		act(() => result.current.setNumericValue("savingsTarget", "450"));
		rerender({ saved: { ...defaults, savingsTarget: 900 } });

		expect(result.current.numericInputs.savingsTarget).toBe("450");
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
		act(() => result.current.setNumericValue("savingsTarget", "450"));
		let first!: Promise<void>;
		let second!: Promise<void>;
		act(() => {
			first = result.current.save();
			second = result.current.save();
		});
		expect(updateSettings).toHaveBeenCalledTimes(1);
		expect(updateSettings).toHaveBeenCalledWith(
			expect.objectContaining({ savingsTarget: 450 }),
			{ retry: false },
		);
		expect(result.current.saving).toBe(true);

		rerender({ saved: { ...defaults, savingsTarget: 450 } });
		expect(result.current.numericInputs.savingsTarget).toBe("450");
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
		act(() => result.current.setNumericValue("savingsTarget", "450"));
		await act(async () => result.current.save());

		expect(result.current.numericInputs.savingsTarget).toBe("450");
		expect(result.current.dirtyNumericFields.savingsTarget).toBe(true);
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);
		expect(result.current.saving).toBe(false);
	});

	it("an external save of the same values clears the draft without losing typed input", async () => {
		const updateSettings = vi.fn(async () => {
			throw new Error("Offline");
		});
		const { result, rerender } = renderDraft(updateSettings);
		act(() => result.current.setNumericValue("savingsTarget", "450"));
		await act(async () => result.current.save());
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);

		// An external retry saved the same values: nothing is unsaved, so the
		// error hides while the typed input stays in the form.
		rerender({ saved: { ...defaults, savingsTarget: 450 } });
		expect(result.current.numericInputs.savingsTarget).toBe("450");
		expect(result.current.dirty).toBe(false);
		expect(result.current.saveFailed).toBe(false);

		// A later saved snapshot re-dirties the preserved typed input.
		rerender({ saved: { ...defaults, savingsTarget: 900 } });
		expect(result.current.numericInputs.savingsTarget).toBe("450");
		expect(result.current.dirty).toBe(true);
	});

	it("keeps an all-cards-deselected draft dirty when recovery restores null cards", async () => {
		const card: Account = {
			...financialModelFixture.accounts[5]!,
			id: "card",
			name: "Test card",
			kind: "credit_card",
		};
		const updateSettings = vi.fn(async () => {
			throw new Error("Offline");
		});
		const { result, rerender } = renderHook(
			({ saved }) =>
				useSafeSpendingDraft({
					settings: saved,
					updateSettings,
					accounts: [card],
					schedules: [],
					automatic: {
						cards: [card.id],
						cash: [],
						bills: [],
						income: [],
						candidateBills: [],
						candidateIncome: [],
					},
				}),
			{ initialProps: { saved: defaults } as DraftProps },
		);
		act(() => result.current.selections.toggleAccount(card.id));
		expect(result.current.draft.cardAccountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);
		await act(async () => result.current.save());

		rerender({ saved: defaults });
		expect(result.current.draft.cardAccountIds).toEqual([]);
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);
	});

	it("collapses a card toggle back to automatic null", () => {
		const card: Account = {
			...financialModelFixture.accounts[5]!,
			id: "card",
			name: "Test card",
			kind: "credit_card",
		};
		const newCard: Account = { ...card, id: "new-card", name: "New card" };
		type Props = {
			saved: SafeSpendingSettings;
			accounts: Account[];
			automatic: {
				cards: string[];
				cash: string[];
				bills: string[];
				income: string[];
				candidateBills: string[];
				candidateIncome: string[];
			};
		};
		const empty = {
			cash: [],
			bills: [],
			income: [],
			candidateBills: [],
			candidateIncome: [],
		};
		const { result, rerender } = renderHook(
			({ saved, accounts, automatic }: Props) =>
				useSafeSpendingDraft({
					settings: saved,
					updateSettings: vi.fn(async () => {}),
					accounts,
					schedules: [],
					automatic,
				}),
			{
				initialProps: {
					saved: defaults,
					accounts: [card],
					automatic: { ...empty, cards: [card.id] },
				} as Props,
			},
		);
		// Automatic until picked: toggling the only card off is explicit none.
		expect(result.current.draft.cardAccountIds).toBeNull();
		act(() => result.current.selections.toggleAccount(card.id));
		expect(result.current.draft.cardAccountIds).toEqual([]);
		// Toggling it back on returns to the automatic set: null, not a
		// frozen explicit list.
		act(() => result.current.selections.toggleAccount(card.id));
		expect(result.current.draft.cardAccountIds).toBeNull();
		// A later-added card is tracked automatically again.
		rerender({
			saved: defaults,
			accounts: [card, newCard],
			automatic: { ...empty, cards: [card.id, newCard.id] },
		});
		expect(result.current.selections.trackedIds).toEqual([card.id, newCard.id]);
	});

	it("keeps the dirty draft when the mutation resolves with a null scope-change result", async () => {
		const updateSettings = vi.fn(async () => null);
		const { result } = renderDraft(updateSettings);
		act(() => result.current.setNumericValue("savingsTarget", "450"));
		await act(async () => result.current.save());

		expect(result.current.numericInputs.savingsTarget).toBe("450");
		expect(result.current.dirtyNumericFields.savingsTarget).toBe(true);
		expect(result.current.dirty).toBe(true);
		expect(result.current.saveFailed).toBe(true);
		expect(result.current.saving).toBe(false);
	});
});
