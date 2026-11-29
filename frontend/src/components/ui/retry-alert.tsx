import type { ReactNode } from "react";
import { AlertCircle } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/lib/utils.ts";

/** One query failure with an optional retry action and a stable alert layout. */
export function RetryAlert({
	message,
	onRetry,
	retryLabel = "Retry",
	icon = false,
	className,
	retryClassName,
	alertLabel,
}: {
	message: ReactNode;
	onRetry?: () => void;
	retryLabel?: string;
	icon?: boolean;
	className?: string;
	retryClassName?: string;
	alertLabel?: string;
}) {
	return (
		<Alert
			variant="destructive"
			aria-label={alertLabel}
			className={cn("items-start", className)}
		>
			{icon && <AlertCircle size={16} aria-hidden="true" />}
			<AlertDescription className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
				<div className="min-w-0 flex-1 break-words">{message}</div>
				{onRetry && (
					<Button
						type="button"
						variant="link"
						className={cn("shrink-0", retryClassName)}
						onClick={() => void onRetry()}
					>
						{retryLabel}
					</Button>
				)}
			</AlertDescription>
		</Alert>
	);
}
