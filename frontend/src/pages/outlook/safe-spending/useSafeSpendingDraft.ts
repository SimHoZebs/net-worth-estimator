import { useCallback, useMemo, useRef, useState } from "react";
import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { Account } from "@/domain/model.ts";
import type { SafeSpendingSettingsUpdate } from "@/state/useSafeSpendingSettings.ts";
import {
	resolveSafeSpendingSelections,
	safeSpendingSelectionToggles,
	type SafeSpendingAutomatic,
	type SafeSpendingSelectionUpdate,
} from "./useSafeSpendingSelections.ts";
import {
	applySafeSpendingNumericInputs,
	changedIds,
	dirtySafeSpendingNumericFields,
	safeSpendingNumericInputs,
	sameIds,
	type SafeSpendingNumericInputs,
	type SafeSpendingNumericKey,
} from "./safeSpendingDraft.ts";

type DraftState = {
	/** Unsaved selection changes. Null stored dimensions resolve from the
	 * server-owned automatic sets, so the draft never copies saved settings. */
	overrides: Partial<SafeSpendingSettings>;
	inputOverrides: Partial<Record<SafeSpendingNumericKey, string>>;
};

const emptyOverrides: Partial<SafeSpendingSettings> = {};
const emptyInputOverrides: Partial<Record<SafeSpendingNumericKey, string>> = {};

type SafeSpendingSelections = ReturnType<typeof resolveSafeSpendingSelections>;
type SafeSpendingSelection = SafeSpendingSelections &
	ReturnType<typeof safeSpendingSelectionToggles>;

/** One dirty breakdown: numeric field flags plus per-selection changed ids. */
type DirtyBreakdown = {
	numeric: Record<SafeSpendingNumericKey, boolean>;
	trackedIds: Set<string>;
	spendingIds: Set<string>;
	incomeIds: Set<string>;
	billIds: Set<string>;
	dirty: boolean;
};

function numericInputsOf(
	settings: SafeSpendingSettings,
	overrides: Partial<Record<SafeSpendingNumericKey, string>>,
): SafeSpendingNumericInputs {
	const values = safeSpendingNumericInputs(settings);
	for (const key of Object.keys(overrides) as SafeSpendingNumericKey[])
		values[key] = overrides[key] ?? values[key];
	return values;
}

function numericInputsAreComplete(inputs: SafeSpendingNumericInputs): boolean {
	return Object.values(inputs).every((value) => {
		if (value.trim() === "") return false;
		return Number.isFinite(Number(value));
	});
}

function dirtyBreakdown(
	baseline: SafeSpendingSettings,
	baselineSelections: SafeSpendingSelections,
	draftSelections: SafeSpendingSelections,
	numericInputs: SafeSpendingNumericInputs,
): DirtyBreakdown {
	const numeric = dirtySafeSpendingNumericFields(baseline, numericInputs);
	const trackedIds = changedIds(
		baselineSelections.trackedIds,
		draftSelections.trackedIds,
	);
	const spendingIds = changedIds(
		baselineSelections.spendingIds,
		draftSelections.spendingIds,
	);
	const incomeIds = changedIds(
		baselineSelections.incomeScheduleIds,
		draftSelections.incomeScheduleIds,
	);
	const billIds = changedIds(
		baselineSelections.trackedBillIds,
		draftSelections.trackedBillIds,
	);
	const dirty =
		Object.values(numeric).some(Boolean) ||
		!sameIds(baselineSelections.trackedIds, draftSelections.trackedIds) ||
		!sameIds(baselineSelections.spendingIds, draftSelections.spendingIds) ||
		!sameIds(
			baselineSelections.incomeScheduleIds,
			draftSelections.incomeScheduleIds,
		) ||
		!sameIds(baselineSelections.trackedBillIds, draftSelections.trackedBillIds);
	return { numeric, trackedIds, spendingIds, incomeIds, billIds, dirty };
}

/** Owns one open detail view's unsaved changes. Saved settings stay in the
 * persisted settings hook (the saved-plus-optimistic source); this draft
 * keeps only overrides plus typed input strings, so saved updates never need
 * adoption: overrides simply re-resolve against the new saved baseline. */
export function useSafeSpendingDraft({
	settings,
	updateSettings,
	accounts,
	schedules,
	automatic,
	displayToday,
}: {
	settings: SafeSpendingSettings;
	updateSettings: SafeSpendingSettingsUpdate;
	accounts: Account[];
	schedules: Schedule[];
	automatic: SafeSpendingAutomatic;
	displayToday: string;
}) {
	const [state, setState] = useState<DraftState>(() => ({
		overrides: emptyOverrides,
		inputOverrides: emptyInputOverrides,
	}));
	const [saving, setSaving] = useState(false);
	const [saveFailed, setSaveFailed] = useState(false);
	const savingRef = useRef(false);

	const selectionInput = useMemo(
		() => ({ accounts, schedules, automatic, displayToday }),
		[accounts, schedules, automatic, displayToday],
	);

	// Effective draft settings: saved baseline plus unsaved changes, with
	// typed numeric strings applied over the top.
	const draftSettings = useMemo(
		() =>
			applySafeSpendingNumericInputs(
				{ ...settings, ...state.overrides },
				numericInputsOf(settings, state.inputOverrides),
			),
		[settings, state.overrides, state.inputOverrides],
	);

	const updateDraftSettings: SafeSpendingSelectionUpdate = useCallback(
		(next) => {
			setSaveFailed(false);
			setState((previous) => ({
				inputOverrides: previous.inputOverrides,
				overrides: { ...previous.overrides, ...next },
			}));
		},
		[],
	);

	const setNumericValue = useCallback(
		(key: SafeSpendingNumericKey, value: string) => {
			setSaveFailed(false);
			setState((previous) => ({
				overrides: previous.overrides,
				inputOverrides: { ...previous.inputOverrides, [key]: value },
			}));
		},
		[],
	);

	const output = useMemo(() => {
		const baselineSelections = resolveSafeSpendingSelections({
			...selectionInput,
			settings,
		});
		const draftSelections = resolveSafeSpendingSelections({
			...selectionInput,
			settings: draftSettings,
		});
		const numericInputs = numericInputsOf(settings, state.inputOverrides);
		const breakdown = dirtyBreakdown(
			settings,
			baselineSelections,
			draftSelections,
			numericInputs,
		);
		const selections: SafeSpendingSelection = {
			...draftSelections,
			...safeSpendingSelectionToggles(
				draftSelections,
				draftSettings,
				updateDraftSettings,
				selectionInput.automatic,
			),
		};
		return {
			selections,
			numericInputs,
			dirtyNumericFields: breakdown.numeric,
			dirtyTrackedIds: breakdown.trackedIds,
			dirtySpendingIds: breakdown.spendingIds,
			dirtyIncomeIds: breakdown.incomeIds,
			dirtyBillIds: breakdown.billIds,
			dirty: breakdown.dirty,
		};
		// settings and selections flow through selectionInput and draftSettings.
	}, [
		selectionInput,
		settings,
		state.inputOverrides,
		draftSettings,
		updateDraftSettings,
	]);

	// A save in flight counts as dirty until it lands, so the detail keeps
	// showing unsaved state through the optimistic update.
	const dirty = saving || output.dirty;
	const numericInputs = output.numericInputs;

	const save = useCallback(async () => {
		if (!dirty || savingRef.current) return;
		savingRef.current = true;
		setSaving(true);
		setSaveFailed(false);
		const inputs = numericInputsOf(settings, state.inputOverrides);
		if (!numericInputsAreComplete(inputs)) {
			// Never PUT partially typed numbers; the form keeps the typed
			// input and the error asks for review.
			setSaveFailed(true);
			savingRef.current = false;
			setSaving(false);
			return;
		}
		const next = applySafeSpendingNumericInputs(
			{ ...settings, ...state.overrides },
			inputs,
		);
		try {
			const pending = updateSettings(next, { retry: false });
			if (!pending) throw new Error("Budget settings are not ready.");
			const result = await pending;
			if (result === null) throw new Error("Budget settings were not saved.");
			// Saved: unsaved changes and typed input clear against the new baseline.
			setState({ overrides: emptyOverrides, inputOverrides: {} });
		} catch {
			// Failed: typed input and overrides stay so nothing is lost; the
			// settings cache already restored the pre-write snapshot.
			setSaveFailed(true);
		} finally {
			savingRef.current = false;
			setSaving(false);
		}
	}, [dirty, settings, state.overrides, state.inputOverrides, updateSettings]);

	return {
		draft: draftSettings,
		selections: output.selections,
		numericInputs,
		dirtyNumericFields: output.dirtyNumericFields,
		dirtyTrackedIds: output.dirtyTrackedIds,
		dirtySpendingIds: output.dirtySpendingIds,
		dirtyIncomeIds: output.dirtyIncomeIds,
		dirtyBillIds: output.dirtyBillIds,
		dirty,
		saving,
		saveFailed: saveFailed && dirty,
		setNumericValue,
		updateDraftSettings,
		save,
	};
}
