/**
 * One busy-state wrapper for a mutation whose failure is already published by
 * the write itself. Callers keep their own success work and inline error text;
 * only the busy toggle and the success/failure branch are shared.
 */
export async function runMutation<T>({
	call,
	success,
	onBusy,
}: {
	call: () => Promise<T>;
	success?: (result: T) => void;
	onBusy: (busy: boolean) => void;
}): Promise<T> {
	onBusy(true);
	try {
		const result = await call();
		if (result) success?.(result);
		return result;
	} finally {
		onBusy(false);
	}
}
