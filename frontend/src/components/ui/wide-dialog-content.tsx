import type { ComponentProps, ReactNode } from "react";
import { cn } from "@/lib/utils.ts";
import {
	DialogContent,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";

/**
 * Wide analysis dialog surface. An eyebrow and title, when supplied, keep the
 * same header markup and order as the analysis dialogs they replace.
 */
export function WideDialogContent({
	eyebrow,
	title,
	className,
	children,
	...props
}: ComponentProps<typeof DialogContent> & {
	eyebrow?: ReactNode;
	title?: ReactNode;
}) {
	return (
		<DialogContent
			className={cn(
				"max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl",
				className,
			)}
			{...props}
		>
			{eyebrow !== undefined || title !== undefined ? (
				<DialogHeader>
					{eyebrow !== undefined && (
						<p className="mb-2 text-xs font-bold tracking-widest text-muted-foreground">
							{eyebrow}
						</p>
					)}
					{title !== undefined && <DialogTitle>{title}</DialogTitle>}
				</DialogHeader>
			) : null}
			{children}
		</DialogContent>
	);
}
