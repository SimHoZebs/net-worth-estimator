import { useSyncExternalStore } from "react";
import {
	getUserScope,
	subscribeUserScope,
	type UserScope,
} from "@/auth/resourceScope.ts";
import { ApiHttpError } from "../api/index.ts";
import { useServerStatus } from "./workspaceResources.ts";
import { useWorkspaceWriteError } from "./workspaceWrites.ts";

/** Verified user scope for the mounted session. */
export function useUserScope(): UserScope {
	return useSyncExternalStore(subscribeUserScope, getUserScope);
}

/** Read-only state from server policy and the latest write denial. */
export function useUserReadOnly() {
	const status = useServerStatus();
	const error = useWorkspaceWriteError();
	return Boolean(
		(status.data?.readOnly ?? true) ||
		(error instanceof ApiHttpError && error.status === 403),
	);
}
