import type { ReactNode } from "react";
import { AlertCircle } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Button } from "@/components/ui/button.tsx";

/**
 * One query-failure alert. The message and the retry label stay at the call
 * site so each query names its own scope and keeps its own wording.
 */
export function RetryAlert({
	message,
	onRetry,
	retryLabel = "Retry",
	retryVariant = "link",
	retrySize,
	retryClassName,
	icon = false,
	alertVariant = "destructive",
	alertClassName,
	alertLabel,
	role,
	descriptionClassName,
	separateRetry = true,
	retryOutside = false,
}: {
	message: ReactNode;
	onRetry?: () => void;
	retryLabel?: string;
	retryVariant?: "link" | "outline" | "secondary" | "default" | "ghost";
	retrySize?: "sm" | "default";
	retryClassName?: string;
	icon?: boolean;
	alertVariant?: "default" | "destructive";
	alertClassName?: string;
	alertLabel?: string;
	role?: string;
	descriptionClassName?: string;
	/** Whitespace between prose and the retry control. */
	separateRetry?: boolean;
	/** Keep the retry control outside the description, as some alerts do. */
	retryOutside?: boolean;
}) {
	const retryButton = onRetry ? (
		<Button
			type="button"
			variant={retryVariant}
			size={retrySize}
			className={retryClassName}
			onClick={() => void onRetry()}
		>
			{retryLabel}
		</Button>
	) : null;
	return (
		<Alert
			variant={alertVariant}
			role={role ?? "alert"}
			aria-label={alertLabel}
			className={alertClassName}
		>
			{icon && <AlertCircle size={16} aria-hidden="true" />}
			<AlertDescription className={descriptionClassName}>
				{message}
				{!retryOutside && retryButton ? (
					<>
						{separateRetry ? " " : null}
						{retryButton}
					</>
				) : null}
			</AlertDescription>
			{retryOutside ? retryButton : null}
		</Alert>
	);
}
