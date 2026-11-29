import { Suspense, lazy } from "react";
import type { WorkspaceOverlays } from "./useWorkspaceOverlays.ts";
import { Button } from "@/components/ui/button.tsx";
import {
	Dialog,
	DialogClose,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";

export function WorkspaceInvalidLink({ onClose }: { onClose: () => void }) {
	return (
		<section
			aria-label="Invalid workspace link"
			className="grid justify-items-start gap-4 p-6"
		>
			<h2 className="text-2xl">Invalid workspace link</h2>
			<p>
				Invalid or conflicting dialog parameters. Check the address or continue
				on this page.
			</p>
			<Button variant="secondary" onClick={onClose}>
				Continue on this page
			</Button>
		</section>
	);
}

const EvidenceDialog = lazy(() =>
	import("../components/EvidenceDialog.tsx").then((module) => ({
		default: module.EvidenceDialog,
	})),
);
const CurrentPositionDialog = lazy(() =>
	import("../components/evidence/CurrentPositionDialog.tsx").then((module) => ({
		default: module.CurrentPositionDialog,
	})),
);
// Editors and their row forms are interaction-only: keep them out of the
// boot chunk and fetch the one the user opens.
const WorkspaceEditor = lazy(() =>
	import("../components/WorkspaceEditor.tsx").then((module) => ({
		default: module.WorkspaceEditor,
	})),
);

export function WorkspaceEvidence({
	overlays,
}: {
	overlays: WorkspaceOverlays;
}) {
	const target = overlays.evidence;
	if (!target) return null;
	const title =
		target.kind === "position"
			? "The basis of your net worth"
			: target.kind === "failure"
				? "Underfunding evidence"
				: "The next 30 days";
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) overlays.closeEvidence();
			}}
		>
			<DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl">
				<DialogHeader>
					{target.kind === "position" && (
						<p className="mb-2 text-xs font-bold tracking-widest text-muted-foreground">
							Current position
						</p>
					)}
					<DialogTitle>{title}</DialogTitle>
				</DialogHeader>
				<Suspense
					fallback={
						<div aria-busy="true">
							<p className="m-0 text-sm text-muted-foreground">
								Loading evidence…
							</p>
						</div>
					}
				>
					{target.kind === "position" ? (
						<CurrentPositionDialog />
					) : (
						<EvidenceDialog target={target} />
					)}
				</Suspense>
			</DialogContent>
		</Dialog>
	);
}

export function WorkspaceDialogs({
	overlays,
}: {
	overlays: WorkspaceOverlays;
}) {
	// The unavailable notice is a modal dialog. The mobile navigation
	// sheet is modal too, so the library keeps the two ordered without a
	// custom presence counter.
	if (overlays.unavailable)
		return (
			<Dialog
				open
				onOpenChange={(next) => {
					if (!next) overlays.closeUnavailable();
				}}
			>
				<DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto">
					<DialogHeader>
						<DialogTitle>Linked item unavailable</DialogTitle>
						<DialogDescription>
							Item missing or unavailable in this workspace.
						</DialogDescription>
					</DialogHeader>
					<DialogFooter>
						<DialogClose render={<Button variant="secondary" />}>
							Close message
						</DialogClose>
					</DialogFooter>
				</DialogContent>
			</Dialog>
		);
	if (!overlays.editor) return null;
	return (
		<Suspense fallback={null}>
			<WorkspaceEditor
				target={overlays.editor}
				onClose={overlays.closeEditor}
			/>
		</Suspense>
	);
}
