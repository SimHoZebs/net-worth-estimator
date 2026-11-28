import { useState, type ReactNode } from "react";
import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import { Button } from "@/components/ui/button.tsx";
import { FieldError } from "@/components/ui/field.tsx";
import {
	Dialog,
	DialogBody,
	DialogContent,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";
import { useBeforeUnload } from "../../state/useBeforeUnload.ts";

/**
 * Shared close contract for editor dialogs. Dirty tracking, the busy guard,
 * and failed-save state stay with each form; only the discard decision is
 * shared. Busy forms never ask and never close.
 */
export function useDiscardGuard({
	dirty,
	busy,
}: {
	dirty: boolean;
	busy: boolean;
}) {
	const [confirming, setConfirming] = useState(false);
	useBeforeUnload(dirty || busy);
	return {
		confirming,
		setConfirming,
		dismissConfirm: () => setConfirming(false),
		requestClose: (close: () => void) => {
			if (busy) return;
			if (dirty) setConfirming(true);
			else close();
		},
	};
}

/** Nested confirmation for discarding an editor. Lives outside any form. */
export function DiscardConfirm({
	open,
	onContinue,
	onDiscard,
	busy = false,
	title = "Discard changes?",
	description = "Your entries are not saved yet. Discarding closes the editor without saving.",
}: {
	open: boolean;
	onContinue: () => void;
	onDiscard: () => void;
	/** In-flight operation: keep the editor mounted by disabling dismissal. */
	busy?: boolean;
	title?: string;
	description?: string;
}) {
	return (
		<AlertDialog
			open={open}
			onOpenChange={(next) => {
				if (!next && !busy) onContinue();
			}}
		>
			<AlertDialogContent>
				<AlertDialogHeader>
					<AlertDialogTitle>{title}</AlertDialogTitle>
				</AlertDialogHeader>
				<AlertDialogDescription>{description}</AlertDialogDescription>
				<AlertDialogFooter>
					<AlertDialogCancel disabled={busy}>
						Continue editing
					</AlertDialogCancel>
					<AlertDialogAction
						variant="destructive"
						disabled={busy}
						onClick={() => {
							if (!busy) onDiscard();
						}}
					>
						Discard changes
					</AlertDialogAction>
				</AlertDialogFooter>
			</AlertDialogContent>
		</AlertDialog>
	);
}

/**
 * One dialog, one form, one footer. Dialogs whose form lives elsewhere (the
 * account editor splits identity from detail forms) compose Dialog,
 * useDiscardGuard, and DiscardConfirm directly instead.
 */
export function EditorDialog({
	title,
	onClose,
	dirty,
	busy,
	error,
	submitLabel,
	pendingLabel = "Saving…",
	submitDisabled,
	onSubmit,
	children,
}: {
	title: string;
	onClose: () => void;
	dirty: boolean;
	busy: boolean;
	error: string | null;
	submitLabel: string;
	pendingLabel?: string;
	submitDisabled?: boolean;
	onSubmit: () => void;
	children: ReactNode;
}) {
	const guard = useDiscardGuard({ dirty, busy });
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) guard.requestClose(onClose);
			}}
		>
			<DialogContent
				fullScreenOnMobile
				className="overflow-hidden sm:max-h-[calc(100dvh-2rem)] sm:max-w-3xl"
			>
				<DialogHeader className="max-sm:p-4 max-sm:pr-12">
					<DialogTitle>{title}</DialogTitle>
				</DialogHeader>
				<form
					className="flex min-h-0 flex-1 flex-col"
					onSubmit={(event) => {
						event.preventDefault();
						onSubmit();
					}}
				>
					<DialogBody className="flex flex-col gap-4 max-sm:px-4 max-sm:pb-4">
						{children}
						{error ? <FieldError>{error}</FieldError> : null}
					</DialogBody>
					<DialogFooter className="max-sm:mx-0 max-sm:mb-0 max-sm:rounded-none max-sm:px-4 max-sm:pt-3 max-sm:pb-[max(0.75rem,env(safe-area-inset-bottom))]">
						<Button
							type="button"
							variant="outline"
							onClick={() => guard.requestClose(onClose)}
						>
							Cancel
						</Button>
						<Button type="submit" disabled={busy || submitDisabled}>
							{busy ? pendingLabel : submitLabel}
						</Button>
					</DialogFooter>
				</form>
				<DiscardConfirm
					open={guard.confirming}
					onContinue={guard.dismissConfirm}
					onDiscard={onClose}
					busy={busy}
				/>
			</DialogContent>
		</Dialog>
	);
}
