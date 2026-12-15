import { useCallback, useEffect, useRef, useState } from "react";
import { getApiBaseUrl } from "../api/runtime.ts";
import { getLogoutUrl } from "../api/generated/endpoints.ts";
import { waypointLogoutFetch } from "../api/waypoint-fetch.ts";
import { isRecord } from "../domain/guards.ts";
import {
	cancelResourceQueries,
	clearResourceQueryCache,
	serverQueryClient,
} from "../state/serverQuery.ts";
import {
	acceptUserScope,
	userScopeKey,
	canonicalApiBaseUrl,
	getUserScope,
	suspendUserScope,
} from "./resourceScope.ts";
import {
	announceSessionChange,
	listenForSessionChanges,
} from "./sessionChanges.ts";
import type { Session } from "./sessionContext.ts";
import { discoverSession, sessionScopeInput } from "./sessionDiscovery.ts";
import { dismissKey, notifyError } from "../state/notifications.ts";

interface SessionOwner {
	session: Session;
	apiBaseUrl: string;
}

interface LogoutAttempt extends SessionOwner {
	checkedSession?: SessionOwner;
}

interface Verification {
	controller: AbortController;
	pending?: Promise<void>;
	error?: string;
}

function sameOwner(a: SessionOwner, b: SessionOwner): boolean {
	return (
		canonicalApiBaseUrl(a.apiBaseUrl) === canonicalApiBaseUrl(b.apiBaseUrl) &&
		a.session.resource.id === b.session.resource.id &&
		a.session.user?.subject === b.session.user?.subject
	);
}

/** Every field a consumer can render from the session. A recheck that
 * changes none of these keeps the previous session object, so the shell
 * does not rerender for a no-op focus/visibility check; a sign-in flip
 * from another tab changes `authenticated` (and usually grants) and so
 * still publishes a fresh session. */
function sameUserVisibleSession(a: Session, b: Session): boolean {
	return (
		a.enabled === b.enabled &&
		a.provider === b.provider &&
		a.authenticated === b.authenticated &&
		a.allowed === b.allowed &&
		a.accountURL === b.accountURL &&
		a.resource.id === b.resource.id &&
		a.resource.permissions.length === b.resource.permissions.length &&
		a.resource.permissions.every(
			(permission, index) => permission === b.resource.permissions[index],
		) &&
		a.user.subject === b.user.subject &&
		a.user.name === b.user.name
	);
}

/** React owns the display state; refs guard work before the next render. */
export function useResourceSession() {
	const [session, setSession] = useState<Session | null>(null);
	const [status, setStatus] = useState<{
		phase: "checking" | "ready" | "denied" | "unavailable";
		error: string;
	}>({ phase: "checking", error: "" });
	const [logoutPending, setLogoutPending] = useState(false);
	const [retryPending, setRetryPending] = useState(false);
	const owner = useRef<SessionOwner | null>(null);
	const verification = useRef<Verification | null>(null);
	const signingOut = useRef<LogoutAttempt | null>(null);
	const mounted = useRef(false);
	const verify = useCallback(function verifySession(): Promise<void> {
		verification.current?.controller.abort();
		const check: Verification = { controller: new AbortController() };
		verification.current = check;
		const { signal } = check.controller;
		const previous = owner.current;
		const apiBaseUrl = getApiBaseUrl();
		// Stale-while-revalidate: the first check fails closed, but later
		// rechecks keep the verified scope, workspace, and query results
		// mounted until discovery proves the owner changed or denies access.
		// Suspending upfront wiped the UI on every focus event and on
		// transient outages, which flickered and hid usable data.
		const pending = previous ? null : suspendUserScope();
		// A denial is terminal for this boundary. Guests are provisioned
		// automatically, so sign-in stays an explicit Configs action; this
		// path never starts an identity-provider redirect.
		const denyAccess = (next: SessionOwner) => {
			owner.current = next;
			setSession(next.session);
			setStatus({
				phase: "denied",
				error: "This user does not have access.",
			});
		};
		check.pending = (async () => {
			try {
				if (!previous) await cancelResourceQueries();
				else await Promise.resolve();
				if (signal.aborted) return;
				const next = {
					session: await discoverSession(signal, apiBaseUrl),
					apiBaseUrl,
				};
				if (signal.aborted) return;
				if (
					canonicalApiBaseUrl(apiBaseUrl) !==
					canonicalApiBaseUrl(getApiBaseUrl())
				)
					throw new Error("The API address changed. Retry the session check.");
				// Verification during logout must not remount financial screens.
				if (signingOut.current) {
					signingOut.current.checkedSession = next;
					return;
				}
				const input = sessionScopeInput(next.session, apiBaseUrl);
				const changed =
					!previous ||
					userScopeKey(
						sessionScopeInput(previous.session, previous.apiBaseUrl),
					) !== userScopeKey(input);
				if (!previous) {
					if (changed) {
						await clearResourceQueryCache();
					}
					if (signal.aborted) return;
					if (!next.session.allowed) {
						denyAccess(next);
						return;
					}
					const verified = acceptUserScope(input, pending!);
					if (!verified || signal.aborted) return;
					owner.current = next;
					setSession(next.session);
					setStatus({ phase: "ready", error: "" });
					dismissKey("session");
					if (changed) announceSessionChange();
					return;
				}
				// A rejected request needs a fresh scope even if the same account returns.
				if (!changed && getUserScope().status === "ready") {
					if (!next.session.allowed) {
						suspendUserScope();
						await cancelResourceQueries();
						if (signal.aborted) return;
						const activeLogout = signingOut.current as LogoutAttempt | null;
						if (activeLogout) {
							activeLogout.checkedSession = next;
							return;
						}
						await clearResourceQueryCache();
						if (signal.aborted) return;
						denyAccess(next);
						return;
					}
					if (signal.aborted) return;
					// An unchanged-owner recheck keeps the previous session
					// and status objects when nothing user-visible changed,
					// so focus/visibility checks do not rerender the shell.
					// A recovered outage still flips status back to ready.
					if (!sameUserVisibleSession(previous.session, next.session)) {
						owner.current = next;
						setSession(next.session);
					}
					setStatus((current) =>
						current.phase === "ready" && current.error === ""
							? current
							: { phase: "ready", error: "" },
					);
					dismissKey("session");
					return;
				}
				const hardPending = suspendUserScope();
				await cancelResourceQueries();
				if (signal.aborted) return;
				const activeLogout = signingOut.current as LogoutAttempt | null;
				if (activeLogout) {
					activeLogout.checkedSession = next;
					return;
				}
				await clearResourceQueryCache();
				if (signal.aborted) return;
				if (!next.session.allowed) {
					denyAccess(next);
					return;
				}
				const verified = acceptUserScope(input, hardPending);
				if (!verified || signal.aborted) return;
				owner.current = next;
				setSession(next.session);
				setStatus({ phase: "ready", error: "" });
				dismissKey("session");
				if (changed) announceSessionChange();
			} catch (cause) {
				if (signal.aborted) return;
				check.error =
					cause instanceof Error
						? cause.message
						: "Authentication status is unavailable.";
				const failureError = check.error;
				setStatus((current) =>
					current.phase === "unavailable" && current.error === failureError
						? current
						: { phase: "unavailable", error: failureError },
				);
				// First-load outages render in the layout body; only a
				// revalidation floats, since a verified account is mounted.
				if (previous)
					notifyError("session", check.error, {
						label: "Retry access check",
						onAction: () => verifySession(),
						pendingLabel: "Checking…",
					});
			}
		})().finally(() => {
			check.pending = undefined;
		});
		return check.pending;
	}, []);
	const refresh = useCallback(() => {
		// Background revalidation keeps the verified account mounted.
		// Only the first check (no owner yet) uses the checking state; later
		// checks stay silent until discovery proves a new owner, a denial,
		// or an outage that keeps stale data visible.
		if (!owner.current) setStatus({ phase: "checking", error: "" });
		return verify();
	}, [verify]);
	// The full-page retry owns its own pending flag: focus/visibility checks
	// call refresh directly and must never flicker the button.
	const retry = useCallback(async () => {
		setRetryPending(true);
		try {
			// Direct verification keeps the outage body mounted while it runs.
			// refresh() would set the checking phase and unmount the button.
			await verify();
		} finally {
			if (mounted.current) setRetryPending(false);
		}
	}, [verify]);

	const logout = useCallback(async () => {
		if (signingOut.current || !owner.current) return;
		const attempt: LogoutAttempt = { ...owner.current };
		signingOut.current = attempt;
		setLogoutPending(true);
		setStatus((previous) => ({ ...previous, error: "" }));
		dismissKey("session-logout");
		try {
			const cache = serverQueryClient();
			const response = await cache
				.getMutationCache()
				.build(cache, {
					mutationKey: [
						"auth-logout",
						attempt.apiBaseUrl,
						attempt.session.user?.subject,
					],
					// A logout response carries a redirect body. Retire it with
					// the attempt instead of retaining it in the shared cache.
					gcTime: 0,
					retry: false,
					mutationFn: () => {
						if (signingOut.current !== attempt)
							throw new Error("The active session changed.");
						// Logout returns a redirect body, not the JSON envelope
						// the generated client models, so it uses the
						// raw-response mutator with the generated URL builder.
						return waypointLogoutFetch(getLogoutUrl(), {
							method: "POST",
							baseUrl: attempt.apiBaseUrl,
							headers: {
								"Waypoint-Resource": attempt.session.resource.id,
							},
						});
					},
				})
				.execute(undefined);
			if (signingOut.current !== attempt) return;
			if (!response.ok) {
				if (response.status === 409) await refresh();
				throw new Error("Sign-out failed. Please retry.");
			}
			suspendUserScope();
			// Local logout can complete even when prior discovery failed.
			if (verification.current) verification.current.error = undefined;
			setStatus({ phase: "checking", error: "" });
			await clearResourceQueryCache();
			announceSessionChange();
			const result: unknown = await response.json();
			while (verification.current?.pending) await verification.current.pending;
			if (signingOut.current !== attempt) return;
			if (verification.current?.error)
				throw new Error(verification.current.error);
			if (
				attempt.checkedSession?.session.authenticated &&
				!sameOwner(attempt, attempt.checkedSession)
			)
				throw new Error("Your session changed. Retry the session check.");
			if (!isRecord(result) || typeof result.logoutURL !== "string")
				throw new Error("Sign-out failed. Please retry.");
			window.location.assign(result.logoutURL);
		} catch (cause) {
			if (signingOut.current !== attempt) return;
			signingOut.current = null;
			const error = cause instanceof Error ? cause.message : "Sign-out failed.";
			if (getUserScope().status === "pending" && !verification.current?.error)
				await refresh();
			if (mounted.current) setStatus((previous) => ({ ...previous, error }));
			// Notify last: the refresh above can drive a scope transition
			// that clears the stack, which must not swallow this failure.
			notifyError("session-logout", error);
		} finally {
			if (
				mounted.current &&
				(!signingOut.current || signingOut.current === attempt)
			) {
				signingOut.current = null;
				setLogoutPending(false);
			}
		}
	}, [refresh]);

	useEffect(() => {
		mounted.current = true;
		void verify();
		const check = () => void refresh();
		const stopChanges = listenForSessionChanges(check);
		const visible = () => {
			if (document.visibilityState === "visible") check();
		};
		const restored = (event: PageTransitionEvent) => {
			if (event.persisted) check();
		};
		window.addEventListener("focus", check);
		window.addEventListener("waypoint:authentication-required", check);
		window.addEventListener("pageshow", restored);
		document.addEventListener("visibilitychange", visible);
		return () => {
			stopChanges();
			window.removeEventListener("focus", check);
			window.removeEventListener("waypoint:authentication-required", check);
			window.removeEventListener("pageshow", restored);
			document.removeEventListener("visibilitychange", visible);
			mounted.current = false;
			verification.current?.controller.abort();
			signingOut.current = null;
			owner.current = null;
			suspendUserScope();
			void clearResourceQueryCache();
		};
	}, [refresh, verify]);
	return {
		...status,
		session,
		logoutPending,
		retryPending,
		refresh,
		retry,
		logout,
	};
}
