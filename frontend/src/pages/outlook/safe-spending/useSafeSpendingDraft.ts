import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { Account } from "@/domain/model.ts";
import type { SafeSpendingSettingsUpdate } from "@/state/useSafeSpendingSettings.ts";
import {
	resolveSafeSpendingSelections,
	safeSpendingSelectionToggles,
	type SafeSpendingAutomatic,
} from "./useSafeSpendingSelections.ts";
import {
	applySafeSpendingNumericInputs,
	changedIds,
	dirtySafeSpendingNumericFields,
	safeSpendingNumericInputs,
	sameIds,
	sameSafeSpendingSettings,
	type SafeSpendingNumericInputs,
	type SafeSpendingNumericKey,
} from "./safeSpendingDraft.ts";

type DraftState = {
	baseline: SafeSpendingSettings;
	draft: SafeSpendingSettings;
	inputOverrides: Partial<Record<SafeSpendingNumericKey, string>>;
	adoptedSettings: SafeSpendingSettings;
	failedSettingsRevision: number | null;
};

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

const emptyDirty: DirtyBreakdown = {
	numeric: { cycleStartDay: false, cardPayoffDay: false, savingsTarget: false },
	trackedIds: new Set(),
	spendingIds: new Set(),
	incomeIds: new Set(),
	billIds: new Set(),
	dirty: false,
};

function numericInputsOf(
	draft: SafeSpendingSettings,
	overrides: Partial<Record<SafeSpendingNumericKey, string>>,
): SafeSpendingNumericInputs {
	const values = safeSpendingNumericInputs(draft);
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
	draft: SafeSpendingSettings,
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
		baseline.incomeScheduleIds,
		draft.incomeScheduleIds,
	);
	const billIds = changedIds(
		baselineSelections.trackedBillIds,
		draftSelections.trackedBillIds,
	);
	const dirty =
		Object.values(numeric).some(Boolean) ||
		!sameIds(baselineSelections.trackedIds, draftSelections.trackedIds) ||
		!sameIds(baselineSelections.spendingIds, draftSelections.spendingIds) ||
		!sameIds(baseline.incomeScheduleIds, draft.incomeScheduleIds) ||
		!sameIds(baselineSelections.trackedBillIds, draftSelections.trackedBillIds);
	return { numeric, trackedIds, spendingIds, incomeIds, billIds, dirty };
}

/** Owns one open detail view's configuration draft; the persisted settings
 * hook remains the saved/optimistic source for preview and transactions. */
export function useSafeSpendingDraft({
	settings,
	settingsMutating,
	settingsRevision,
	updateSettings,
	accounts,
	schedules,
	automatic,
	displayToday,
}: {
	settings: SafeSpendingSettings;
	settingsMutating: boolean;
	settingsRevision: number;
	updateSettings: SafeSpendingSettingsUpdate;
	accounts: Account[];
	schedules: Schedule[];
	automatic: SafeSpendingAutomatic;
	displayToday: string;
}) {
	const [state, setState] = useState<DraftState>(() => ({
		baseline: structuredClone(settings),
		draft: structuredClone(settings),
		inputOverrides: emptyInputOverrides,
		adoptedSettings: settings,
		failedSettingsRevision: null,
	}));
	const [saving, setSaving] = useState(false);
	const [saveFailed, setSaveFailed] = useState(false);
	const savingRef = useRef(false);
	const settingsRevisionRef = useRef(settingsRevision);
	useEffect(() => {
		settingsRevisionRef.current = settingsRevision;
	}, [settingsRevision]);

	const selectionInput = useMemo(
		() => ({ accounts, schedules, automatic, displayToday }),
		[accounts, schedules, automatic, displayToday],
	);

	// Resolve selections once per render; reuse raw results for effective outputs.
	const raw = useMemo(() => {
		const rawBaselineSelections = resolveSafeSpendingSelections({
			...selectionInput,
			settings: state.baseline,
		});
		const rawDraftSelections = resolveSafeSpendingSelections({
			...selectionInput,
			settings: state.draft,
		});
		const rawNumericInputs = numericInputsOf(state.draft, state.inputOverrides);
		const rawDirty = dirtyBreakdown(
			state.baseline,
			rawBaselineSelections,
			state.draft,
			rawDraftSelections,
			rawNumericInputs,
		);
		const stagedSettings = numericInputsAreComplete(rawNumericInputs)
			? applySafeSpendingNumericInputs(state.draft, rawNumericInputs)
			: undefined;
		return { rawDraftSelections, rawDirty, stagedSettings };
	}, [selectionInput, state.baseline, state.draft, state.inputOverrides]);

	const savedSettingsChanged = !sameSafeSpendingSettings(
		state.adoptedSettings,
		settings,
	);
	const savedMatchesDraft =
		raw.stagedSettings !== undefined &&
		sameSafeSpendingSettings(settings, raw.stagedSettings);
	const recoveringFailedSave =
		saveFailed &&
		state.failedSettingsRevision !== null &&
		settingsRevision === state.failedSettingsRevision;
	const adopting =
		!saving &&
		!settingsMutating &&
		!recoveringFailedSave &&
		savedSettingsChanged &&
		(!raw.rawDirty.dirty || savedMatchesDraft);

	// React render-time adjustment: commit adoption; re-render terminates it.
	if (adopting) {
		setState({
			baseline: structuredClone(settings),
			draft: structuredClone(settings),
			inputOverrides: emptyInputOverrides,
			adoptedSettings: settings,
			failedSettingsRevision: null,
		});
		setSaveFailed(false);
	}

	const baseline = adopting ? settings : state.baseline;
	const draft = adopting ? settings : state.draft;
	const inputOverrides = adopting ? emptyInputOverrides : state.inputOverrides;

	const updateDraftSettings = useCallback(
		(next: Partial<SafeSpendingSettings>) => {
			setSaveFailed(false);
			setState((previous) => ({
				baseline: adopting ? structuredClone(settings) : previous.baseline,
				draft: {
					...(adopting ? settings : previous.draft),
					...next,
				},
				inputOverrides: adopting ? {} : previous.inputOverrides,
				adoptedSettings: adopting ? settings : previous.adoptedSettings,
				failedSettingsRevision: null,
			}));
		},
		[adopting, settings],
	);

	const output = useMemo(() => {
		// Not adopting => effective baseline/draft equal raw state; reuse.
		const draftSelections = adopting
			? resolveSafeSpendingSelections({ ...selectionInput, settings: draft })
			: raw.rawDraftSelections;
		const numericInputs = numericInputsOf(draft, inputOverrides);
		const effectiveDirty = adopting ? emptyDirty : raw.rawDirty;
		const selections: SafeSpendingSelection = {
			...draftSelections,
			...safeSpendingSelectionToggles(
				draftSelections,
				draft,
				updateDraftSettings,
				selectionInput.automatic,
			),
		};
		return {
			selections,
			numericInputs,
			dirtyNumericFields: effectiveDirty.numeric,
			dirtyTrackedIds: effectiveDirty.trackedIds,
			dirtySpendingIds: effectiveDirty.spendingIds,
			dirtyIncomeIds: effectiveDirty.incomeIds,
			dirtyBillIds: effectiveDirty.billIds,
			dirty: effectiveDirty.dirty,
		};
	}, [
		adopting,
		draft,
		inputOverrides,
		selectionInput,
		raw.rawDraftSelections,
		raw.rawDirty,
		updateDraftSettings,
	]);

	const setNumericValue = useCallback(
		(key: SafeSpendingNumericKey, value: string) => {
			setSaveFailed(false);
			setState((previous) => ({
				baseline: adopting ? structuredClone(settings) : previous.baseline,
				draft: adopting ? structuredClone(settings) : previous.draft,
				inputOverrides: {
					...(adopting ? {} : previous.inputOverrides),
					[key]: value,
				},
				adoptedSettings: adopting ? settings : previous.adoptedSettings,
				failedSettingsRevision: null,
			}));
		},
		[adopting, settings],
	);

	const dirty = output.dirty;
	const numericInputs = output.numericInputs;

	const save = useCallback(async () => {
		if (!dirty || savingRef.current) return;
		savingRef.current = true;
		setSaving(true);
		setSaveFailed(false);
		setState((previous) => ({
			...previous,
			failedSettingsRevision: null,
		}));
		const next = applySafeSpendingNumericInputs(draft, numericInputs);
		try {
			const pending = updateSettings(next, { retry: false });
			if (!pending) throw new Error("Budget settings are not ready.");
			const result = await pending;
			if (result === null) throw new Error("Budget settings were not saved.");
			setState({
				baseline: structuredClone(next),
				draft: structuredClone(next),
				inputOverrides: {},
				adoptedSettings: next,
				failedSettingsRevision: null,
			});
		} catch {
			setSaveFailed(true);
			setState((previous) => ({
				...previous,
				failedSettingsRevision: settingsRevisionRef.current,
			}));
		} finally {
			savingRef.current = false;
			setSaving(false);
		}
	}, [dirty, draft, numericInputs, updateSettings]);

	return {
		baseline,
		draft,
		selections: output.selections,
		numericInputs,
		dirtyNumericFields: output.dirtyNumericFields,
		dirtyTrackedIds: output.dirtyTrackedIds,
		dirtySpendingIds: output.dirtySpendingIds,
		dirtyIncomeIds: output.dirtyIncomeIds,
		dirtyBillIds: output.dirtyBillIds,
		dirty,
		saving,
		saveFailed: adopting ? false : saveFailed,
		setNumericValue,
		updateDraftSettings,
		save,
	};
}
