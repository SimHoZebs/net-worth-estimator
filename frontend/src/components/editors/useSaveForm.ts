import { useState } from "react";

/**
 * The save loop every editor form shares. Field state and inline error text
 * stay owned by the form; this hook owns validation-before-save, the busy
 * flag, and the close-on-confirmed-save contract.
 */
export function useSaveForm<T>({
	validate,
	save,
	onSaved,
	failureMessage,
	onBusy,
}: {
	initial: T;
	/** Return an error message to block saving, or null to continue. */
	validate: () => string | null;
	/** Perform the write and notification; return true or a result with inline error. */
	save: () => Promise<boolean | { ok: boolean; error?: string }>;
	onSaved: () => void;
	/** Inline failure text, kept at the form where the wording belongs. */
	failureMessage?: string;
	/** Mirror busy state into a parent-owned detail contract. */
	onBusy?: (busy: boolean) => void;
}) {
	const [error, setError] = useState<string | null>(null);
	const [saving, setSaving] = useState(false);

	const submit = async () => {
		if (saving) return;
		const invalid = validate();
		if (invalid) {
			setError(invalid);
			return;
		}
		setSaving(true);
		onBusy?.(true);
		setError(null);
		const result = await save();
		const ok = typeof result === "boolean" ? result : result.ok;
		const resultError = typeof result === "boolean" ? undefined : result.error;
		setSaving(false);
		onBusy?.(false);
		if (ok) onSaved();
		else setError(resultError ?? failureMessage ?? null);
	};

	return { error, setError, saving, submit };
}
