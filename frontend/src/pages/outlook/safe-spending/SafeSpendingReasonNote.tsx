import { TriangleAlert } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";

/** One warning note listing each known reason a shown amount is unknown,
 * once. Amount slots keep the plain Unavailable text; the causes live here
 * so they are stated once per surface instead of repeated in every slot.
 * Renders nothing when no known reason is present. */
export function SafeSpendingReasonNote({
	messages,
}: {
	messages: readonly string[];
}) {
	if (messages.length === 0) return null;
	return (
		<Alert variant="warning">
			<TriangleAlert size={16} aria-hidden="true" />
			<AlertDescription>
				<ul className="m-0 grid list-disc gap-1 ps-4">
					{messages.map((message) => (
						<li key={message}>{message}</li>
					))}
				</ul>
			</AlertDescription>
		</Alert>
	);
}
