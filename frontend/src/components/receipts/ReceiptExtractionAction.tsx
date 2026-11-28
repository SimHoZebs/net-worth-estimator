import { Check, LoaderCircle, ScanLine } from "lucide-react";
import { Button } from "@/components/ui/button.tsx";

export type ReceiptExtractionStatus =
	| "unavailable"
	| "ready"
	| "extracting"
	| "complete";

export function ReceiptExtractionAction({
	status,
	disabled,
	onExtract,
}: {
	status: ReceiptExtractionStatus;
	disabled: boolean;
	onExtract: () => void;
}) {
	const extracting = status === "extracting";
	const complete = status === "complete";
	return (
		<div className="flex flex-col gap-2">
			<Button
				variant={extracting ? "default" : "secondary"}
				disabled={status === "unavailable" || disabled || extracting}
				aria-busy={extracting}
				onClick={onExtract}
			>
				{extracting ? (
					<LoaderCircle
						size={16}
						aria-hidden="true"
						className="shrink-0 motion-safe:animate-spin"
					/>
				) : complete ? (
					<Check size={16} aria-hidden="true" />
				) : (
					<ScanLine size={16} aria-hidden="true" />
				)}
				{extracting ? "Extracting details…" : "Extract details"}
			</Button>
			<p
				className={`text-xs ${complete ? "text-success-text" : "text-muted-foreground"}`}
				role="status"
			>
				{extracting
					? "Scanning the receipt. Your attachment is saved."
					: status === "unavailable"
						? "Extraction is not configured. Enter the details below."
						: complete
							? "Receipt details extracted. Review them before you confirm."
							: "Extraction proposes details for review. Your corrections stay separate."}
			</p>
		</div>
	);
}
