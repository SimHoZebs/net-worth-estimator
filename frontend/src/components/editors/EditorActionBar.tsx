import type { ComponentProps, ReactNode, Ref } from "react";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/lib/utils.ts";

export type EditorActionBarProps = {
	/** Discard-guard close for the host (dirty editors confirm first). */
	onCancel: () => void;
	/** Save label in the idle state ("Save changes", "Add transaction", …). */
	saveLabel: string;
	/** Save label while saving. Defaults to "Saving…". */
	pendingLabel?: string;
	/** In-flight save: the Save button disables and shows the pending label. */
	saving?: boolean;
	/** Host-computed disable reason (pristine form, loading detail, …). */
	saveDisabled?: boolean;
	/** Id of the host form the Save button submits. */
	form?: string;
	/** Optional left-hand group (transaction sheet links); actions stay right. */
	leading?: ReactNode;
	/** Ref for the Save button (account page focus restore). */
	saveButtonRef?: Ref<HTMLButtonElement>;
	/** Opaque host surface behind the bar. Dialogs and sheets sit on popover;
	 * the account page sits on the page background. */
	surface?: "popover" | "page";
} & Omit<ComponentProps<"div">, "children" | "onClick" | "ref"> & {
		ref?: Ref<HTMLDivElement>;
	};

/**
 * One Cancel/Save bar for every edit session: editor dialogs, the account
 * editor, the transaction sheet, and the account detail page. The bar is an
 * opaque surface strip (top border, host background, safe-area-aware mobile
 * padding) with a row of right-aligned actions that wraps instead of
 * stacking. Hosts own edge placement and responsive positioning through
 * className; Cancel is always outline.
 */
export function EditorActionBar({
	onCancel,
	saveLabel,
	pendingLabel = "Saving…",
	saving = false,
	saveDisabled = false,
	form,
	leading,
	saveButtonRef,
	surface = "popover",
	className,
	ref,
	...rest
}: EditorActionBarProps) {
	return (
		<div
			data-editor-action-bar
			{...rest}
			ref={ref}
			className={cn(
				"flex flex-wrap items-center gap-2 border-t border-border px-4 py-3",
				surface === "page" ? "bg-background" : "bg-popover",
				"max-sm:pr-[max(1rem,env(safe-area-inset-right))]",
				"max-sm:pb-[max(0.75rem,env(safe-area-inset-bottom))]",
				"max-sm:pl-[max(1rem,env(safe-area-inset-left))]",
				className,
			)}
		>
			{leading}
			<div className="ml-auto flex flex-wrap items-center justify-end gap-2">
				<Button
					type="button"
					variant="outline"
					className="max-sm:min-h-11"
					onClick={onCancel}
				>
					Cancel
				</Button>
				<Button
					ref={saveButtonRef}
					type="submit"
					form={form}
					className="max-sm:min-h-11"
					disabled={saveDisabled || saving}
				>
					{saving ? pendingLabel : saveLabel}
				</Button>
			</div>
		</div>
	);
}
