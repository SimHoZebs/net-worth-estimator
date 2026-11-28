import type { ReactNode, Ref } from "react";
import { Check } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import {
	Card,
	CardAction,
	CardDescription,
	CardFooter,
	CardHeader,
	CardTitle,
} from "@/components/ui/card.tsx";

/**
 * Shared shell for integration connection pages. Provider-owned reconnect
 * forms, OAuth scan windows and focus handoff are passed in as children and
 * refs; the shell owns only layout, the connected badge and the read-only
 * notice.
 */
export function ConnectionPanel({
	connected,
	heading,
	headingRef,
	readOnly,
	readOnlyNotice,
	children,
	aside,
}: {
	connected: boolean;
	heading: ReactNode;
	headingRef?: Ref<HTMLHeadingElement>;
	readOnly: boolean;
	readOnlyNotice: ReactNode;
	children: ReactNode;
	aside?: ReactNode;
}) {
	return (
		<div className="grid gap-6">
			{!connected && (
				<header className="flex flex-wrap items-start justify-between gap-4">
					<h2
						ref={headingRef}
						tabIndex={headingRef ? -1 : undefined}
						className="m-0 text-xl font-semibold sm:text-2xl"
					>
						{heading}
					</h2>
					<Badge variant="secondary">Not connected</Badge>
				</header>
			)}
			{readOnly && (
				<Alert
					variant="default"
					role="note"
					className="border-warning-border bg-warning-bg text-warning-text"
				>
					<AlertDescription className="text-sm text-warning-text">
						{readOnlyNotice}
					</AlertDescription>
				</Alert>
			)}
			<div className="grid items-start gap-6 xl:grid-cols-3">
				<div className="min-w-0 xl:col-span-2">{children}</div>
				{aside}
			</div>
		</div>
	);
}

/** Connected-provider card with one icon, title and badge vocabulary. */
export function ConnectionCard({
	name,
	icon,
	titleRef,
	headerClassName = "flex items-start gap-3",
	stackClassName = "min-w-0",
	description,
	actions,
	children,
	footer,
}: {
	name: ReactNode;
	icon: ReactNode;
	titleRef?: Ref<HTMLHeadingElement>;
	headerClassName?: string;
	stackClassName?: string;
	description?: ReactNode;
	actions?: ReactNode;
	children?: ReactNode;
	footer?: ReactNode;
}) {
	return (
		<Card>
			<CardHeader>
				<div className={headerClassName}>
					<span className="inline-grid size-11 shrink-0 place-items-center rounded-md bg-success-bg text-success-text">
						{icon}
					</span>
					<div className={stackClassName}>
						<CardTitle>
							<h3
								ref={titleRef}
								tabIndex={titleRef ? -1 : undefined}
								className="flex items-center gap-2"
							>
								{name}
								<Badge
									variant="default"
									className="bg-success-bg text-success-text"
								>
									<Check size={14} aria-hidden="true" />
									Connected
								</Badge>
							</h3>
						</CardTitle>
						{description && <CardDescription>{description}</CardDescription>}
					</div>
				</div>
				{actions && (
					<CardAction className="flex flex-wrap gap-3 max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-2 max-sm:justify-self-start">
						{actions}
					</CardAction>
				)}
			</CardHeader>
			{children}
			{footer && <CardFooter>{footer}</CardFooter>}
		</Card>
	);
}
