import type { ComponentProps, ReactNode } from "react";
import { cn } from "@/lib/utils.ts";
import {
	DialogBody,
	DialogContent,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";

/**
 * Wide analysis dialog surface. An eyebrow and title, when supplied, keep the
 * same header markup and order as the analysis dialogs they replace. The
 * header stays fixed while the body scrolls inside the capped popup.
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
			className={cn("flex flex-col overflow-hidden sm:max-w-3xl", className)}
			{...props}
		>
			{eyebrow !== undefined || title !== undefined ? (
				<DialogHeader>
					{eyebrow !== undefined && (
						<p className="mb-2 type-eyebrow">{eyebrow}</p>
					)}
					{title !== undefined && <DialogTitle>{title}</DialogTitle>}
				</DialogHeader>
			) : null}
			<DialogBody className="flex flex-col gap-4">{children}</DialogBody>
		</DialogContent>
	);
}
