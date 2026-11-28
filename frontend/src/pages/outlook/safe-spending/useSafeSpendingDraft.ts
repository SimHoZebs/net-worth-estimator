import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { Account } from "@/domain/model.ts";
import type { SafeSpendingSettingsUpdate } from "@/state/useSafeSpendingSettings.ts";
import {
	resolveSafeSpendingSelections,
	useSafeSpendingSelections,
} from "./useSafeSpendingSelections.ts";
import {
	changedIds,
	sameIds,
	sameSafeSpendingSettings,
} from "./safeSpendingDraft.ts";

const ignoreSettingsUpdate = () => {};

type DraftState = {
	baseline: SafeSpendingSettings;
	draft: SafeSpendingSettings;
	adoptedSettings: SafeSpendingSettings;
	failedSettingsRevision: number | null;
};

/**
 * Owns one open detail view's configuration draft. The only editable fields
 * are the selected cash accounts and tracked cards; every other setting stays
 * at its saved value.
 */
export function useSafeSpendingDraft({
	settings,
	settingsMutating,
	settingsRevision,
	updateSettings,
	accounts,
}: {
	settings: SafeSpendingSettings;
	settingsMutating: boolean;
	settingsRevision: number;
	updateSettings: SafeSpendingSettingsUpdate;
	accounts: Account[];
}) {
	const [state, setState] = useState<DraftState>(() => ({
		baseline: structuredClone(settings),
		draft: structuredClone(settings),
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

	const stateSelectionsDirty = useMemo(() => {
		const saved = resolveSafeSpendingSelections({
			accounts,
			settings: state.baseline,
		});
		const staged = resolveSafeSpendingSelections({
			accounts,
			settings: state.draft,
		});
		return (
			!sameIds(saved.trackedIds, staged.trackedIds) ||
			!sameIds(saved.spendingIds, staged.spendingIds)
		);
	}, [accounts, state.baseline, state.draft]);
	const savedSettingsChanged = !sameSafeSpendingSettings(
		state.adoptedSettings,
		settings,
	);
	const savedMatchesDraft = sameSafeSpendingSettings(settings, state.draft);
	const recoveringFailedSave =
		saveFailed &&
		state.failedSettingsRevision !== null &&
		settingsRevision === state.failedSettingsRevision;
	const adopting =
		!saving &&
		!settingsMutating &&
		!recoveringFailedSave &&
		savedSettingsChanged &&
		(!stateSelectionsDirty || savedMatchesDraft);
	const baseline = adopting ? settings : state.baseline;
	const draft = adopting ? settings : state.draft;

	useEffect(() => {
		if (!adopting) return;
		// Commit the adopted server snapshot so a later external update cannot
		// expose stale draft state that only looked clean for one render.
		// oxlint-disable-next-line react/set-state-in-effect
		setState({
			baseline: structuredClone(settings),
			draft: structuredClone(settings),
			adoptedSettings: settings,
			failedSettingsRevision: null,
		});
		// oxlint-disable-next-line react/set-state-in-effect
		setSaveFailed(false);
	}, [adopting, settings]);

	const updateDraftSettings = useCallback(
		(next: Partial<SafeSpendingSettings>) => {
			setSaveFailed(false);
			setState((previous) => ({
				baseline: adopting ? structuredClone(settings) : previous.baseline,
				draft: { ...(adopting ? settings : previous.draft), ...next },
				adoptedSettings: adopting ? settings : previous.adoptedSettings,
				failedSettingsRevision: null,
			}));
		},
		[adopting, settings],
	);

	const baselineSelections = useSafeSpendingSelections({
		accounts,
		settings: baseline,
		updateSettings: ignoreSettingsUpdate,
	});
	const selections = useSafeSpendingSelections({
		accounts,
		settings: draft,
		updateSettings: updateDraftSettings,
	});

	const dirtyTrackedIds = useMemo(
		() => changedIds(baselineSelections.trackedIds, selections.trackedIds),
		[baselineSelections.trackedIds, selections.trackedIds],
	);
	const dirtySpendingIds = useMemo(
		() => changedIds(baselineSelections.spendingIds, selections.spendingIds),
		[baselineSelections.spendingIds, selections.spendingIds],
	);
	const dirty =
		!sameIds(baselineSelections.trackedIds, selections.trackedIds) ||
		!sameIds(baselineSelections.spendingIds, selections.spendingIds);

	const save = useCallback(async () => {
		if (!dirty || savingRef.current) return;
		savingRef.current = true;
		setSaving(true);
		setSaveFailed(false);
		setState((previous) => ({ ...previous, failedSettingsRevision: null }));
		try {
			const pending = updateSettings(draft, { retry: false });
			if (!pending) throw new Error("Settings are not ready.");
			const result = await pending;
			if (result === null) throw new Error("Settings were not saved.");
			setState({
				baseline: structuredClone(draft),
				draft: structuredClone(draft),
				adoptedSettings: draft,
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
	}, [dirty, draft, updateSettings]);

	return {
		baseline,
		draft,
		selections,
		dirtyTrackedIds,
		dirtySpendingIds,
		dirty,
		saving,
		saveFailed: adopting ? false : saveFailed,
		updateDraftSettings,
		save,
	};
}
