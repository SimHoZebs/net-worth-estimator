import { useIsMutating, useMutationState } from "@tanstack/react-query";
import {
	createAmountPreset,
	deleteAmountPreset,
	moveAmountPreset,
	updateAmountPreset,
} from "@/api/generated/endpoints.ts";
import { importModel as importModelRequest } from "@/api/generated/endpoints.ts";
import {
	ApiHttpError,
	type AmountPreset,
	type FinancialModel,
	type ServerStatus,
	READ_ONLY_IMPORT_MESSAGE,
	toGeneratedAmountPreset,
	toGeneratedFinancialModel,
} from "@/api/index.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { refreshQueries, runScopedMutation } from "@/state/scopedState.ts";
import { serverQueryClient } from "@/state/serverQuery.ts";
import { useUserScope } from "@/state/useUserScope.ts";
import {
	getServerStatus,
	presetsOptions,
	reloadWorkspace,
	statusOptions,
	workspaceIsBusy,
	userResourceKey,
} from "@/state/workspaceResources.ts";
import {
	dismissKey,
	notifyError,
	notifySuccess,
} from "@/state/notifications.ts";

export function workspaceWriteKey(kind: "model" | "presets") {
	return ["workspace-write", getUserScope().key, kind] as const;
}

/** Backend save envelope: saved with issues, or rejected with reasons. */
export interface SaveResult {
	issues?:
		| { code?: string | null; severity: string; message?: string | null }[]
		| null;
	saved?: boolean;
}

function issueText(
	issue: NonNullable<SaveResult["issues"]>[number],
): string | null {
	const message = issue.message || null;
	if (!message) return null;
	return issue.code ? `${message} (${issue.code})` : message;
}

function saveRejection(envelope: SaveResult): string | null {
	if (envelope.saved === false) {
		const messages = (envelope.issues ?? []).map(issueText).filter(Boolean);
		return messages.length
			? messages.join(" ")
			: "The server rejected the change.";
	}
	const errors = (envelope.issues ?? []).filter(
		(issue) => issue.severity === "error",
	);
	if (errors.length) return errors.map(issueText).join(" ");
	return null;
}

/**
 * One immediate save behind a form action: guard the workspace, run the
 * call, surface a rejection notice, then refresh the given queries.
 * Returns true only when the server saved the change and the
 * authoritative refresh completed for the same resource.
 *
 * The save runs inside the single `write("model", …)` Query mutation, so
 * `workspaceIsBusy`/`useWorkspaceSaving` observe it, overlapping saves
 * collapse to one `call`, and transport failures (including 403s) land in
 * the mutation error state that `useWorkspaceWriteError`/`useUserReadOnly`
 * read. The mutation stays silent; this function owns the one notice.
 *
 * Multi-row writes can persist partially before failing, so a rejection or
 * a transport error still reloads authoritative state first through the
 * recovery refresh, which defaults to the success refresh, but only while
 * the original resource stays current. A resource switch at any
 * awaited boundary reports failure silently: no refresh, no stale notice,
 * no success. Returning false always keeps the caller's edited form
 * intact for retry. When the write saved but the reload failed, the
 * notice says exactly that instead of claiming nothing was saved.
 * Success owns the shared "Changes saved." confirmation.
 */
export async function performSave(options: {
	call: () => Promise<{ data: unknown }>;
	refresh: () => Promise<void>;
	/**
	 * Loads authoritative state after a failed or rejected write. Defaults to
	 * `refresh`; a granular success refresh supplies its full fallback here.
	 */
	recover?: () => Promise<void>;
	failureMessage: string;
	/**
	 * Receives an HTTP or envelope rejection message before the save returns
	 * false, so an open dialog can show it inline.
	 */
	onRejected?: (message: string) => void;
	/**
	 * Marks a destructive write as persisted once the server accepts it, before
	 * the authoritative refresh. Callers must not offer the same destructive
	 * action again when only that refresh fails.
	 */
	onPersisted?: () => void;
	/**
	 * Keeps write failures inline in the open editor instead of relying on
	 * a transient notification for an error that needs correction or retry.
	 */
	suppressToast?: boolean;
	/**
	 * Success notice text replacing the shared "Changes saved.", or false
	 * to stay silent on success when the caller owns its own confirmation.
	 */
	successMessage?: string | false;
}): Promise<boolean> {
	const scope = getUserScope();
	if (workspaceIsBusy()) {
		notifyError(
			"workspace",
			"Wait for the current server operation to finish before editing.",
		);
		return false;
	}
	if (scope.status !== "ready") {
		notifyError("workspace", "Load the server workspace before editing it.");
		return false;
	}
	const saved = await write(
		"model",
		async () => {
			let envelope: unknown;
			try {
				envelope = (await options.call()).data;
			} catch (cause) {
				const message =
					cause instanceof Error ? cause.message : options.failureMessage;
				if (scope === getUserScope()) {
					await (options.recover ?? options.refresh)().catch(() => {});
					if (scope === getUserScope()) {
						if (!options.suppressToast) notifyError("workspace", message);
						options.onRejected?.(message);
					}
				}
				throw cause instanceof Error
					? cause
					: new Error(options.failureMessage);
			}
			if (scope !== getUserScope()) return false;
			const rejection = saveRejection(envelope as SaveResult);
			if (rejection) {
				await (options.recover ?? options.refresh)().catch(() => {});
				if (scope === getUserScope()) {
					if (!options.suppressToast) notifyError("workspace", rejection);
					options.onRejected?.(rejection);
				}
				throw new Error(rejection);
			}
			if (scope === getUserScope()) options.onPersisted?.();
			try {
				await options.refresh();
			} catch {
				if (scope !== getUserScope()) return false;
				const message =
					"The change was saved, but the latest server data could not be reloaded. Retry the server request.";
				notifyError("workspace", message);
				throw new Error(message);
			}
			if (scope !== getUserScope()) return false;
			return true;
		},
		{ silent: true },
	);
	if (saved !== true) return false;
	if (scope !== getUserScope()) return false;
	if (options.successMessage !== false)
		notifySuccess(
			"workspace-notice",
			options.successMessage ?? "Changes saved.",
		);
	return true;
}

async function write<T>(
	kind: "model" | "presets",
	perform: () => Promise<T>,
	opts?: { silent?: boolean },
): Promise<T | false> {
	const scope = getUserScope();
	const cache = serverQueryClient();
	const key = workspaceWriteKey(kind);
	if (
		scope.status !== "ready" ||
		(kind === "model" && cache.isMutating({ mutationKey: key }))
	)
		return false;
	const result = await runScopedMutation<T>({
		key,
		mutationFn: async () => {
			const value = await perform();
			if (scope !== getUserScope())
				throw new Error("The active resource changed.");
			return value;
		},
		mutationOnError: (error) => {
			if (opts?.silent) return;
			notifyError(
				kind === "presets" ? "amount-presets" : "workspace",
				error instanceof Error ? error.message : "The server write failed.",
				{
					label: "Retry server request",
					onAction: () => reloadWorkspace(),
					pendingLabel: "Retrying…",
				},
			);
		},
	});
	return result ?? false;
}

export function useWorkspaceSaving() {
	useUserScope();
	return (
		useIsMutating(
			{ mutationKey: workspaceWriteKey("model") },
			serverQueryClient(),
		) > 0
	);
}

export function useWorkspaceWriteError(kind: "model" | "presets" = "model") {
	useUserScope();
	const errors = useMutationState(
		{
			filters: { mutationKey: workspaceWriteKey(kind) },
			select: (mutation) =>
				mutation.state.status === "error" ? mutation.state.error : null,
		},
		serverQueryClient(),
	);
	return errors.at(-1) ?? null;
}

/**
 * Activate a constructed model on a server that holds none yet: uploads it
 * through the model import action and refreshes the server status. This is
 * the recovery path only; replacing a loaded model goes through the
 * reviewed import in Configs.
 */
export async function activateConstructedModel(
	model: FinancialModel,
): Promise<boolean> {
	const scope = getUserScope();
	if (serverQueryClient().isFetching({ queryKey: userResourceKey("status") })) {
		notifyError(
			"workspace",
			"Wait for the current server load to finish before importing.",
		);
		return false;
	}
	return (
		(await write("model", async () => {
			if (getServerStatus()?.hasModel)
				throw new Error(
					"A server model is already loaded. Use the reviewed import action in Configs.",
				);
			if (getServerStatus()?.readOnly)
				throw new ApiHttpError({
					status: 403,
					message: READ_ONLY_IMPORT_MESSAGE,
				});
			const result = await importModelRequest({
				model: toGeneratedFinancialModel(model),
			});
			if (scope !== getUserScope()) return false;
			if (result.data.saved === false)
				throw new Error(
					(result.data.issues ?? [])
						.map((issue) => issue.message)
						.filter(Boolean)
						.join(" "),
				);
			const refreshed = await refreshQueries<ServerStatus>({
				scope,
				invalidate: [userResourceKey("status", scope)],
				fetch: [statusOptions(scope)],
			});
			const status = refreshed[0];
			return (
				scope === getUserScope() &&
				status?.status === "fulfilled" &&
				status.value.hasModel === true
			);
		})) === true
	);
}

async function changePreset(action: () => Promise<{ saved: boolean }>) {
	const scope = getUserScope();
	return (
		(await write("presets", async () => {
			await serverQueryClient().cancelQueries({
				queryKey: userResourceKey("presets", scope),
			});
			const response = await action();
			if (!response.saved)
				throw new Error("The recipe was rejected by the server.");
			const refreshed = await refreshQueries({
				scope,
				invalidate: [userResourceKey("presets", scope)],
				fetch: [presetsOptions(scope)],
			});
			if (scope !== getUserScope() || refreshed.length === 0) return false;
			dismissKey("amount-presets");
			return true;
		})) === true
	);
}
export const createPreset = (preset: AmountPreset) =>
	changePreset(
		async () =>
			(await createAmountPreset(toGeneratedAmountPreset(preset))).data,
	);
export const updatePreset = (preset: AmountPreset) =>
	changePreset(
		async () =>
			(await updateAmountPreset(preset.id, toGeneratedAmountPreset(preset)))
				.data,
	);
export const deletePreset = (id: string) =>
	changePreset(async () => {
		await deleteAmountPreset(id);
		return { saved: true };
	});
export const movePreset = (id: string, beforeId: string | null) =>
	changePreset(async () => {
		await moveAmountPreset({ id, beforeId: beforeId ?? undefined });
		return { saved: true };
	});
