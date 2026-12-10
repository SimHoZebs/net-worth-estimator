import { ExternalLink, Mail } from "lucide-react";
import { useId, useState } from "react";
import { ApiError } from "../../api/http.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import {
	ConnectionCard,
	ConnectionPanel,
} from "@/components/ui/connection-panel.tsx";
import {
	Card,
	CardContent,
	CardDescription,
	CardFooter,
	CardHeader,
	CardTitle,
} from "@/components/ui/card.tsx";
import { Item, ItemContent, ItemDescription } from "@/components/ui/item.tsx";
import { Field, FieldLabel } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import { notifySuccess } from "../../state/notifications.ts";
import {
	disconnectGmail,
	setGmailLookbackDays,
	startGmailConsent,
	useGmailCredential,
} from "../../state/gmail.ts";
import { useUserReadOnly } from "../../state/useUserScope.ts";
import { runMutation } from "../../components/editors/runMutation.ts";
import { GmailReceiptsSection } from "./GmailReceiptsSection.tsx";

// Gmail receipt-discovery connection. The server performs OAuth with the
// read-only scope only; tokens stay server-side and never render here.
// Receipt discovery scans Gmail for purchase and refund receipts below.
export function GmailProviderPanel() {
	const credential = useGmailCredential();
	const readOnly = useUserReadOnly();
	const [busy, setBusy] = useState(false);
	const [confirmingDisconnect, setConfirmingDisconnect] = useState(false);
	const [lookback, setLookback] = useState<string | null>(null);

	if (credential.isPending) {
		return (
			<div className="grid gap-6">
				<Skeleton className="h-40 w-full" label="Loading Gmail connection…" />
			</div>
		);
	}
	if (credential.isError) {
		if (
			credential.error instanceof ApiError &&
			credential.error.status === 503
		) {
			return (
				<div className="grid gap-6">
					<Card>
						<CardHeader>
							<div className="flex items-start gap-3">
								<span className="inline-grid size-11 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground">
									<Mail size={22} aria-hidden="true" />
								</span>
								<div className="min-w-0">
									<CardTitle>
										<h3 className="flex items-center gap-2">
											Gmail
											<Badge variant="secondary">Unavailable</Badge>
										</h3>
									</CardTitle>
								</div>
							</div>
						</CardHeader>
						<CardContent>
							<p className="m-0 text-sm leading-relaxed text-muted-foreground">
								The server administrator has not configured Gmail connection.
								Receipt discovery over Gmail is unavailable until the server
								provides its OAuth credentials.
							</p>
						</CardContent>
					</Card>
				</div>
			);
		}
		return (
			<div className="grid gap-6">
				<RetryAlert
					icon
					message="The Gmail connection could not be loaded."
					onRetry={() => void credential.refetch()}
				/>
			</div>
		);
	}

	const connected = credential.data.connected;

	async function handleConnect() {
		if (readOnly || busy) return;
		setBusy(true);
		// Failures reach the toast from the mutation.
		const started = await startGmailConsent();
		if (!started) {
			setBusy(false);
		}
		// On success the browser leaves for Google; no further local state.
	}

	async function handleDisconnect() {
		if (readOnly || busy) return;
		// Failures reach the toast from the mutation.
		await runMutation({
			call: disconnectGmail,
			onBusy: setBusy,
			success: () => {
				setLookback(null);
				notifySuccess(
					"gmail-notice",
					"Gmail disconnected. Saved tokens are revoked and forgotten.",
				);
			},
		});
		setConfirmingDisconnect(false);
	}

	async function handleLookbackSave(days: number) {
		if (readOnly || busy) return;
		await runMutation({
			call: () => setGmailLookbackDays(days),
			onBusy: setBusy,
			success: () => {
				setLookback(null);
				notifySuccess(
					"gmail-notice",
					`Initial scan window set to ${days} days.`,
				);
			},
		});
	}

	return (
		<ConnectionPanel
			connected={connected}
			heading="Connect Gmail for receipt discovery"
			readOnly={readOnly}
			readOnlyNotice="This workspace is read-only. You can view the connection details. Write access is required to connect, disconnect, or change the scan window."
		>
			{connected ? (
				<ConnectionCard
					name="Gmail"
					icon={<Mail size={22} aria-hidden="true" />}
				>
					<CardContent className="grid gap-5">
						<Item variant="muted">
							<ItemContent>
								<ItemDescription className="line-clamp-none">
									{credential.data.emailAddress && (
										<>Connected as {credential.data.emailAddress}. </>
									)}
									Read-only access: Waypoint can read messages to find receipts.
									It never sends, deletes, or relabels mail.
								</ItemDescription>
								<ItemDescription className="line-clamp-none">
									{credential.data.lastScanAt ? (
										<>
											Last scan{" "}
											<time dateTime={credential.data.lastScanAt}>
												{credential.data.lastScanAt}
											</time>
											. Later scans resume from where the last one stopped.
										</>
									) : (
										<>
											The first scan looks back {credential.data.lookbackDays}{" "}
											days. Later scans resume from where the last one stopped.
										</>
									)}
								</ItemDescription>
							</ItemContent>
						</Item>
						<GmailLookbackEditor
							lookbackDays={credential.data.lookbackDays}
							draft={lookback}
							onDraft={setLookback}
							disabled={readOnly || busy}
							onSave={(days) => void handleLookbackSave(days)}
						/>
						<GmailReceiptsSection readOnly={readOnly} />
					</CardContent>
					<CardFooter>
						{confirmingDisconnect ? (
							<div>
								<p className="mt-0 mb-3 text-sm leading-relaxed text-muted-foreground">
									Disconnect Gmail? Receipt discovery stops and the saved grant
									is revoked. Your financial records stay in Waypoint.
								</p>
								<div className="flex flex-wrap gap-4">
									<Button
										variant="link"
										className="min-h-6 text-danger-text"
										disabled={readOnly || busy}
										onClick={() => void handleDisconnect()}
									>
										{busy ? "Disconnecting…" : "Yes, disconnect"}
									</Button>
									<Button
										variant="link"
										className="min-h-6"
										disabled={busy}
										onClick={() => setConfirmingDisconnect(false)}
									>
										Keep connected
									</Button>
								</div>
							</div>
						) : (
							<Button
								variant="link"
								className="min-h-6 text-danger-text"
								disabled={readOnly || busy}
								onClick={() => setConfirmingDisconnect(true)}
							>
								Disconnect
							</Button>
						)}
					</CardFooter>
				</ConnectionCard>
			) : (
				<Card>
					<CardHeader>
						<div className="flex items-start gap-3">
							<span className="inline-grid size-11 shrink-0 place-items-center rounded-md bg-muted text-muted-foreground">
								<Mail size={22} aria-hidden="true" />
							</span>
							<div className="min-w-0">
								<CardTitle>
									<h3>Gmail</h3>
								</CardTitle>
								<CardDescription>
									Connect Gmail so Waypoint can find purchase receipts in your
									mail. Google asks for read-only access to messages; Waypoint
									cannot send, delete, or relabel mail, and the grant can be
									revoked here at any time.
								</CardDescription>
							</div>
						</div>
					</CardHeader>
					<CardContent>
						<Button
							variant="default"
							disabled={readOnly || busy}
							onClick={() => void handleConnect()}
						>
							{busy ? "Starting…" : "Connect Gmail"}
							<ExternalLink size={14} aria-hidden="true" />
						</Button>
					</CardContent>
				</Card>
			)}
		</ConnectionPanel>
	);
}

function GmailLookbackEditor({
	lookbackDays,
	draft,
	onDraft,
	disabled,
	onSave,
}: {
	lookbackDays: number;
	draft: string | null;
	onDraft: (value: string | null) => void;
	disabled: boolean;
	onSave: (days: number) => void;
}) {
	const lookbackId = useId();
	const lookbackHintId = useId();
	const shown = draft ?? String(lookbackDays);
	const parsed = Number.parseInt(shown, 10);
	const valid = Number.isInteger(parsed) && parsed >= 1 && parsed <= 365;
	return (
		<form
			method="post"
			aria-label="Initial scan window"
			onSubmit={(event) => {
				event.preventDefault();
				if (valid && parsed !== lookbackDays) onSave(parsed);
			}}
		>
			<Field>
				<FieldLabel htmlFor={lookbackId}>Initial scan window (days)</FieldLabel>
				<Input
					id={lookbackId}
					name="lookbackDays"
					type="number"
					min={1}
					max={365}
					required
					disabled={disabled}
					aria-describedby={lookbackHintId}
					value={shown}
					onChange={(event) => onDraft(event.target.value)}
				/>
			</Field>
			<p
				id={lookbackHintId}
				className="mt-1 mb-3 text-sm leading-relaxed text-muted-foreground"
			>
				Allowed range: 1–365 days.
			</p>
			<Button
				variant="secondary"
				type="submit"
				disabled={disabled || !valid || parsed === lookbackDays}
			>
				Save scan window
			</Button>
		</form>
	);
}
