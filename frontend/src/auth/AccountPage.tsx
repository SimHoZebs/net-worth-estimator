import { useContext, useId, useState } from "react";
import { LogOut } from "lucide-react";
import {
	dismissKey,
	notifyError,
	notifySuccess,
} from "../state/notifications.ts";
import { Button } from "@/components/ui/button.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Field } from "@/components/ui/field.tsx";
import {
	Item,
	ItemActions,
	ItemContent,
	ItemDescription,
	ItemGroup,
} from "@/components/ui/item.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import type { FinancialProfile } from "@/api/contracts.ts";
import { useFinancialProfile } from "@/state/useFinancialProfile.ts";
import { FinancialProfileForm } from "./FinancialProfileForm.tsx";
import { redirectToSignIn } from "./navigation.ts";
import { SessionContext } from "./sessionContext.ts";
import { useUserResources } from "./userApi.ts";

export function AccountPage() {
	const account = useContext(SessionContext);
	const session = account?.session ?? null;
	const logout = account?.logout ?? (async () => {});
	const logoutPending = account?.logoutPending ?? false;
	const resources = useUserResources(session);
	const financialProfile = useFinancialProfile(session);
	const profile = resources.details.data?.profile ?? null;
	const sessions = resources.details.data?.sessions ?? [];
	const [nameDraft, setNameDraft] = useState<{
		scopeKey: string;
		profile: typeof profile;
		value: string;
	} | null>(null);
	const displayName =
		nameDraft?.scopeKey === resources.scopeKey && nameDraft.profile === profile
			? nameDraft.value
			: (profile?.displayName ?? "");
	const [oldPassword, setOldPassword] = useState("");
	const [newPassword, setNewPassword] = useState("");
	const displayNameId = useId();
	const currentPasswordId = useId();
	const newPasswordId = useId();
	const loading = resources.details.isPending;
	const detailsError =
		resources.details.isError && profile === null
			? (resources.details.error?.message ??
				"Account details could not be loaded.")
			: null;
	const savingProfile = resources.profile.isPending;
	const savingPassword =
		resources.password.isPending || resources.password.isSuccess;
	const saveBlocked = savingProfile || loading || profile === null;

	if (!session?.allowed) return null;
	if (!session.authenticated) {
		return (
			<section aria-labelledby="account-heading">
				<h2 id="account-heading">Account</h2>
				<p className="text-sm text-muted-foreground">
					Sign in to manage your data.
				</p>
				<Button onClick={redirectToSignIn}>Sign in</Button>
			</section>
		);
	}

	async function onSaveProfile(event: React.FormEvent) {
		event.preventDefault();
		dismissKey("account");
		dismissKey("account-notice");
		try {
			await resources.profile.mutateAsync({
				displayName: displayName.trim(),
			});
			setNameDraft(null);
			notifySuccess("account-notice", "Display name updated.");
		} catch (cause) {
			notifyError(
				"account",
				cause instanceof Error
					? cause.message
					: "The account update was rejected.",
			);
		}
	}

	async function onSaveFinancialProfile(profile: FinancialProfile) {
		dismissKey("account");
		dismissKey("account-notice");
		try {
			await financialProfile.saveProfile(profile);
			notifySuccess("account-notice", "About you updated.");
		} catch (cause) {
			notifyError(
				"account",
				cause instanceof Error
					? cause.message
					: "Your profile could not be saved.",
			);
		}
	}

	async function onChangePassword(event: React.FormEvent) {
		event.preventDefault();
		dismissKey("account");
		dismissKey("account-notice");
		try {
			await resources.password.mutateAsync({ oldPassword, newPassword });
			redirectToSignIn();
		} catch (cause) {
			notifyError(
				"account",
				cause instanceof Error
					? cause.message
					: "The password change was rejected.",
			);
		}
	}

	async function onRevoke(id: string) {
		dismissKey("account");
		dismissKey("account-notice");
		try {
			await resources.revoke.mutateAsync(id);
		} catch (cause) {
			notifyError(
				"account",
				cause instanceof Error
					? cause.message
					: "That session could not be revoked.",
			);
			return;
		}
		try {
			await resources.reload();
			notifySuccess("account-notice", "Session revoked.");
		} catch (cause) {
			notifySuccess("account-notice", "Session revoked.");
			notifyError(
				"account",
				cause instanceof Error
					? cause.message
					: "The session list could not be refreshed.",
			);
		}
	}

	return (
		<section aria-labelledby="account-heading" className="grid max-w-xl gap-8">
			<div className="flex flex-wrap items-start justify-between gap-3">
				<div>
					<h2 id="account-heading" className="m-0">
						Account
					</h2>
					<p className="mb-0 text-sm text-muted-foreground">
						Signed in as {profile?.name ?? session.user?.name ?? "you"}.
					</p>
				</div>
				<Button
					variant="ghost"
					size="sm"
					disabled={logoutPending}
					onClick={() => {
						void logout();
					}}
				>
					<LogOut size={14} aria-hidden="true" />
					{logoutPending ? "Signing out…" : "Sign out"}
				</Button>
			</div>

			{detailsError && (
				<Alert variant="destructive">
					<AlertDescription>{detailsError}</AlertDescription>
					<Button
						variant="link"
						onClick={() => {
							void resources.details.refetch();
						}}
					>
						Retry
					</Button>
				</Alert>
			)}

			<form onSubmit={onSaveProfile} className="grid gap-3">
				<h3 className="m-0 text-base">Profile</h3>
				<Field>
					<Label htmlFor={displayNameId}>Display name</Label>
					<Input
						id={displayNameId}
						value={displayName}
						maxLength={128}
						disabled={loading || profile === null}
						onChange={(event) =>
							setNameDraft({
								scopeKey: resources.scopeKey,
								profile,
								value: event.target.value,
							})
						}
						autoComplete="name"
					/>
				</Field>
				<div>
					<Button type="submit" disabled={saveBlocked}>
						{savingProfile ? "Saving…" : "Save display name"}
					</Button>
				</div>
			</form>

			<section
				id="about-you"
				aria-labelledby="about-you-heading"
				className="grid scroll-mt-6 gap-3"
			>
				<h3 id="about-you-heading" className="m-0 text-base">
					About you
				</h3>
				{financialProfile.query.isPending ? (
					<p role="status" className="m-0 text-sm text-muted-foreground">
						Loading your profile…
					</p>
				) : financialProfile.query.isError ? (
					<Alert variant="destructive">
						<AlertDescription>
							Your profile could not be loaded.{" "}
							{financialProfile.query.error?.message ?? ""}
						</AlertDescription>
						<Button
							variant="link"
							onClick={() => {
								void financialProfile.query.refetch();
							}}
						>
							Retry
						</Button>
					</Alert>
				) : financialProfile.query.data ? (
					<FinancialProfileForm
						view={financialProfile.query.data}
						session={session}
						saving={financialProfile.saving}
						submitLabel="Save about you"
						onSubmit={onSaveFinancialProfile}
					/>
				) : null}
			</section>

			<form onSubmit={onChangePassword} className="grid gap-3">
				<h3 className="m-0 text-base">Password</h3>
				<Field>
					<Label htmlFor={currentPasswordId}>Current password</Label>
					<Input
						id={currentPasswordId}
						type="password"
						value={oldPassword}
						onChange={(event) => setOldPassword(event.target.value)}
						autoComplete="current-password"
					/>
				</Field>
				<Field>
					<Label htmlFor={newPasswordId}>New password</Label>
					<Input
						id={newPasswordId}
						type="password"
						value={newPassword}
						onChange={(event) => setNewPassword(event.target.value)}
						autoComplete="new-password"
					/>
				</Field>
				<div>
					<Button type="submit" variant="secondary" disabled={savingPassword}>
						{savingPassword ? "Changing…" : "Change password"}
					</Button>
				</div>
				<p className="m-0 text-xs text-muted-foreground">
					Changing the password signs you out on every device.
				</p>
			</form>

			<div className="grid gap-3">
				<h3 className="m-0 text-base">Sessions</h3>
				{loading ? (
					<p className="m-0 text-sm text-muted-foreground">Loading sessions…</p>
				) : detailsError ? (
					<p className="m-0 text-sm text-muted-foreground">
						The session list is unavailable.
					</p>
				) : sessions.length === 0 ? (
					<p className="m-0 text-sm text-muted-foreground">
						No other signed-in devices.
					</p>
				) : (
					<ItemGroup role="list" aria-label="Signed-in sessions">
						{sessions.map((item) => (
							<Item key={item.id} role="listitem" variant="outline" size="sm">
								<ItemContent>
									<ItemDescription>
										{item.current ? "This device" : "Another device"} · expires{" "}
										<time dateTime={item.expiresAt}>
											{new Date(item.expiresAt).toLocaleString()}
										</time>
									</ItemDescription>
								</ItemContent>
								{item.current ? null : (
									<ItemActions>
										<Button
											variant="ghost"
											size="sm"
											onClick={() => void onRevoke(item.id)}
										>
											Revoke
										</Button>
									</ItemActions>
								)}
							</Item>
						))}
					</ItemGroup>
				)}
			</div>

			<div className="grid gap-2">
				<h3 className="m-0 text-base">Passkeys</h3>
				{session.accountURL ? (
					<a
						href={session.accountURL}
						className="text-xs font-medium text-primary underline underline-offset-4"
					>
						Manage passkeys on the provider page
					</a>
				) : (
					<p className="m-0 text-xs leading-relaxed text-muted-foreground">
						Passkey management is unavailable in this session.
					</p>
				)}
			</div>
		</section>
	);
}
