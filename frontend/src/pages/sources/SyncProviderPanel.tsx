import { ExternalLink, Landmark, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Button, buttonVariants } from "@/components/ui/button.tsx";
import { CardContent, CardFooter } from "@/components/ui/card.tsx";
import { Separator } from "@/components/ui/separator.tsx";
import { cn } from "@/lib/utils.ts";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import {
	ConnectionCard,
	ConnectionPanel,
} from "@/components/ui/connection-panel.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import {
	disconnectSyncKey,
	triggerSyncNow,
	useSyncCredential,
} from "../../state/syncSettings.ts";
import { notifySuccess } from "../../state/notifications.ts";
import { useServerStatus } from "../../state/workspaceResources.ts";
import { useUserReadOnly, useUserScope } from "../../state/useUserScope.ts";
import { SyncConnectedAccounts } from "./SyncConnectedAccounts.tsx";
import { SyncConnectForm } from "./SyncConnectForm.tsx";
import { SyncHelp } from "./SyncHelp.tsx";
import { SyncOnboarding } from "./SyncOnboarding.tsx";
import { simplefinLinks } from "./simplefinLinks.ts";
import { runMutation } from "../../components/editors/runMutation.ts";

function formatSyncTime(value?: string): string | null {
	if (!value) return null;
	const time = new Date(value);
	if (Number.isNaN(time.getTime())) return null;
	return new Intl.DateTimeFormat(undefined, {
		month: "short",
		day: "numeric",
		hour: "numeric",
		minute: "2-digit",
	}).format(time);
}

export function SyncProviderPanel() {
	const credential = useSyncCredential();
	const configured = credential.data?.configured === true;
	// Status owns read-only gating, so it loads even before sync is
	// configured; the credential gate only controls sync-specific UI.
	const enabled = useUserScope().status === "ready";
	const status = useServerStatus({ enabled });
	const readOnly = useUserReadOnly();
	const [busy, setBusy] = useState(false);
	const [syncing, setSyncing] = useState(false);
	const [confirmingDisconnect, setConfirmingDisconnect] = useState(false);
	const [reconnecting, setReconnecting] = useState(false);
	const reconnectInputRef = useRef<HTMLInputElement>(null);
	const reconnectButtonRef = useRef<HTMLButtonElement>(null);
	const wasReconnecting = useRef(false);
	// Reconnect opens and closes on explicit actions only. Opening moves
	// focus into the revealed token field; closing returns focus to the
	// Reconnect button. Initial mount never moves focus.
	useEffect(() => {
		if (reconnecting) {
			wasReconnecting.current = true;
			reconnectInputRef.current?.focus();
		} else if (wasReconnecting.current) {
			wasReconnecting.current = false;
			reconnectButtonRef.current?.focus();
		}
	}, [reconnecting]);
	// One-time focus owned by the explicit successful connect/disconnect
	// actions. The credential cache updates before the form reports success,
	// so the target heading may mount before or after the action arms focus:
	// each heading reports its node, arming focuses an already-mounted target
	// at once, and mounting focuses an armed target once. Initial and
	// background credential loads never arm it, so they never steal focus.
	const pendingFocus = useRef<"connected" | "connect" | null>(null);
	const connectedNode = useRef<HTMLHeadingElement | null>(null);
	const connectNode = useRef<HTMLHeadingElement | null>(null);
	const focusConnectedHeading = useCallback(
		(node: HTMLHeadingElement | null) => {
			connectedNode.current = node;
			if (node && pendingFocus.current === "connected") {
				pendingFocus.current = null;
				node.focus();
			}
		},
		[],
	);
	const focusConnectHeading = useCallback((node: HTMLHeadingElement | null) => {
		connectNode.current = node;
		if (node && pendingFocus.current === "connect") {
			pendingFocus.current = null;
			node.focus();
		}
	}, []);
	const claimSyncFocus = useCallback((target: "connected" | "connect") => {
		pendingFocus.current = target;
		const node =
			target === "connected" ? connectedNode.current : connectNode.current;
		if (node) {
			pendingFocus.current = null;
			node.focus();
		}
	}, []);
	const since = formatSyncTime(credential.data?.updatedAt);
	const lastSynced = formatSyncTime(status.data?.lastSyncAt);
	const syncUnavailable = status.data?.syncConfigured === false;
	const quotaLimit = status.data ? status.data.syncQuotaLimit : null;
	const quotaRemaining =
		status.data && quotaLimit !== null
			? quotaLimit - status.data.syncQuotaUsed
			: null;

	// The page gates on the provider list; this panel still resolves its own
	// credential query. Never render the disconnected onboarding from a
	// pending read, and never mask a credential failure as disconnected.
	if (credential.isPending) {
		return (
			<div className="grid gap-6">
				<Skeleton className="h-40 w-full" />
			</div>
		);
	}
	if (credential.isError) {
		return (
			<div className="grid gap-6">
				<RetryAlert
					icon
					message="The sync connection could not be loaded."
					onRetry={() => void credential.refetch()}
				/>
			</div>
		);
	}

	async function handleSyncNow() {
		// Failures reach the toast from the sync mutation. The panel never
		// mirrors them inline so one event keeps one place to find.
		await runMutation({
			call: triggerSyncNow,
			onBusy: setSyncing,
			success: () => notifySuccess("sync-notice", "Sync complete."),
		});
	}

	async function handleDisconnect() {
		// Failures reach the toast from the sync mutation.
		await runMutation({
			call: disconnectSyncKey,
			onBusy: setBusy,
			success: () => {
				claimSyncFocus("connect");
				notifySuccess(
					"sync-connection",
					"SimpleFIN disconnected. Your accounts and imported history are kept.",
				);
			},
		});
		setConfirmingDisconnect(false);
	}

	function handleReconnected() {
		setReconnecting(false);
		notifySuccess("sync-connection", "SimpleFIN reconnected.");
	}

	return (
		<ConnectionPanel
			connected={configured}
			heading="Connect bank accounts"
			headingRef={focusConnectHeading}
			readOnly={readOnly}
			readOnlyNotice="This workspace is read-only. You can view the setup guide and connection details. Write access is required to connect, disconnect, or sync."
			aside={!lastSynced && <SyncHelp />}
		>
			{configured ? (
				<ConnectionCard
					name="SimpleFIN"
					icon={<Landmark size={22} aria-hidden="true" />}
					titleRef={focusConnectedHeading}
					headerClassName="flex min-w-0 items-start gap-3"
					stackClassName="grid min-w-0 gap-1"
					description={
						<>
							{since && <>Connected since {since} · </>}
							{lastSynced ? (
								<>
									Last synced{" "}
									<time dateTime={status.data?.lastSyncAt}>{lastSynced}</time>
								</>
							) : (
								"No successful sync yet"
							)}
							{quotaRemaining !== null && quotaLimit !== null && (
								<>
									{" "}
									· {quotaRemaining} out of {quotaLimit} syncs available
								</>
							)}
						</>
					}
					actions={
						<>
							<Button
								variant="default"
								disabled={readOnly || busy || syncing || syncUnavailable}
								onClick={() => void handleSyncNow()}
							>
								<RefreshCw size={16} aria-hidden="true" />
								{syncing ? "Syncing…" : "Sync now"}
							</Button>
							<a
								href={simplefinLinks.home}
								target="_blank"
								rel="noopener noreferrer"
								className={cn(buttonVariants({ variant: "secondary" }))}
							>
								Open SimpleFIN Bridge{" "}
								<ExternalLink size={14} aria-hidden="true" />
								<span className="sr-only"> (opens in a new tab)</span>
							</a>
						</>
					}
				>
					{(status.isError || status.data?.syncError || syncUnavailable) && (
						<CardContent>
							{status.isError && (
								<RetryAlert
									icon
									message="The sync status could not be loaded."
									retryLabel="Reload status"
									onRetry={() => void status.refetch()}
								/>
							)}
							{status.data?.syncError && (
								<Alert className="border-warning-border bg-warning-bg text-warning-text">
									<AlertDescription className="text-warning-text">
										<p className="m-0 text-sm leading-relaxed">
											{status.data.syncError.message}
										</p>
										{status.data.syncError.scope === "connection" && (
											<p className="mt-2 mb-0 text-sm leading-relaxed">
												Other bank logins can keep syncing. Reconnect the
												affected login in SimpleFIN to resume it.
											</p>
										)}
									</AlertDescription>
								</Alert>
							)}
							{syncUnavailable && (
								<Alert
									variant="default"
									role="note"
									className="border-warning-border bg-warning-bg text-warning-text"
								>
									<AlertDescription className="text-sm text-warning-text">
										Your connection is saved, but the server has not enabled
										sync for this user. Ask your server administrator to check
										the sync configuration.
									</AlertDescription>
								</Alert>
							)}
						</CardContent>
					)}
					<Separator />
					<CardContent>
						<SyncConnectedAccounts
							onLinked={(linkedMessage) => {
								notifySuccess("sync-connection", linkedMessage);
							}}
						/>
					</CardContent>
					<CardFooter>
						{reconnecting ? (
							<div>
								<p className="mt-0 mb-3 text-sm leading-relaxed text-muted-foreground">
									Paste a new setup token to replace the saved connection. Your
									accounts and imported history stay in Waypoint.
								</p>
								<SyncConnectForm
									onConnected={handleReconnected}
									inputRef={reconnectInputRef}
								/>
								<div className="mt-3">
									<Button
										variant="link"
										className="min-h-6"
										onClick={() => setReconnecting(false)}
									>
										Cancel reconnect
									</Button>
								</div>
							</div>
						) : confirmingDisconnect ? (
							<div>
								<p className="mt-0 mb-3 text-sm leading-relaxed text-muted-foreground">
									Disconnect SimpleFIN? Future imports will stop. Your existing
									accounts and imported history will stay in Waypoint.
								</p>
								<div className="flex flex-wrap items-center gap-4">
									<Button
										variant="secondary"
										disabled={busy}
										onClick={() => setConfirmingDisconnect(false)}
									>
										Keep connected
									</Button>
									<Button
										variant="link"
										className="min-h-6 text-danger-text"
										disabled={readOnly || busy}
										onClick={() => void handleDisconnect()}
									>
										{busy ? "Disconnecting…" : "Confirm disconnect"}
									</Button>
								</div>
							</div>
						) : (
							<div className="flex flex-wrap items-center gap-4">
								<Button
									variant="link"
									className="min-h-6 text-danger-text"
									disabled={readOnly || busy || syncing}
									onClick={() => setConfirmingDisconnect(true)}
								>
									Disconnect
								</Button>
								<Button
									ref={reconnectButtonRef}
									variant="link"
									className="min-h-6"
									disabled={readOnly || busy || syncing}
									onClick={() => {
										setConfirmingDisconnect(false);
										setReconnecting(true);
									}}
								>
									Reconnect
								</Button>
							</div>
						)}
					</CardFooter>
				</ConnectionCard>
			) : (
				<SyncOnboarding
					onConnected={() => {
						claimSyncFocus("connected");
						notifySuccess("sync-connection", "SimpleFIN connected.");
					}}
				/>
			)}
		</ConnectionPanel>
	);
}
