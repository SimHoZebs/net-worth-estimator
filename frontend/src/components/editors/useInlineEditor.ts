import { useId, useState } from "react";
import type { Recurrence } from "../../domain/recurrence.ts";
import { useDiscardGuard } from "./EditorDialog.tsx";
import { useEditDraft } from "./useEditDraft.ts";

type DraftValue = string | boolean | Recurrence | null;

/**
 * The lifecycle every inline editor shares. Permission rules, validation and
 * the actual save stay with the owner as callbacks; this hook owns the draft,
 * active field, dirty/conflict state, errors, busy state, unload guard and
 * the discard/close decision.
 */
export function useInlineEditor<T extends Record<string, DraftValue>>({
	key,
	source,
	conflictMessage,
	onClose,
	canUpdate,
	onUpdated,
	onReset,
}: {
	key: string;
	source: T;
	conflictMessage: string;
	onClose: () => void;
	canUpdate?: (patch: Partial<T>, field: string) => boolean;
	onUpdated?: (patch: Partial<T>, field: string) => void;
	onReset?: () => void;
}) {
	const edit = useEditDraft(key, source);
	const [activeField, setActiveField] = useState<string | null>(null);
	const [error, setError] = useState<string | null>(null);
	const [saving, setSaving] = useState(false);
	const formId = useId();
	const guard = useDiscardGuard({ dirty: edit.dirty, busy: saving });

	const update = (patch: Partial<T>, field: string) => {
		if (canUpdate && !canUpdate(patch, field)) return false;
		edit.update(patch);
		setActiveField(field);
		setError(null);
		guard.dismissConfirm();
		onUpdated?.(patch, field);
		return true;
	};

	const reset = () => {
		edit.reset();
		setActiveField(null);
		setError(null);
		guard.dismissConfirm();
		onReset?.();
	};

	/** False means the close was blocked; the caller keeps the editor open. */
	const requestClose = () => {
		if (saving) return false;
		if (edit.dirty) {
			guard.requestClose(() => {});
			return false;
		}
		return true;
	};

	const discardAndClose = () => {
		reset();
		onClose();
	};

	/** Return true when a concurrent change blocks the save. */
	const conflictError = () => {
		if (!edit.conflict) return false;
		setError(conflictMessage);
		return true;
	};

	return {
		draft: edit.value,
		dirty: edit.dirty,
		conflict: edit.conflict,
		activeField,
		setActiveField,
		formId,
		error,
		setError,
		saving,
		setSaving,
		confirmCancel: guard.confirming,
		dismissConfirm: guard.dismissConfirm,
		setConfirmCancel: (open: boolean) => {
			// Owners that key off an active field, not dirty state, need the
			// dialog even when the draft equals its source again.
			if (open) {
				if (saving) return;
				guard.setConfirming(true);
			} else guard.dismissConfirm();
		},
		update,
		/** Patch without claiming an active field. */
		patch: edit.update,
		reset,
		requestClose,
		discardAndClose,
		conflictError,
	};
}
