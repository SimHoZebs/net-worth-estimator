import { FileJson } from "lucide-react";
import type { ReactNode } from "react";
import type { FinancialModel } from "../../api/index.ts";
import { Dialog, DialogFooter } from "@/components/ui/dialog.tsx";
import { WideDialogContent } from "@/components/ui/wide-dialog-content.tsx";

export function ModelImportPreview({
	model,
	eyebrow,
	onClose,
	children,
	footer,
}: {
	model: FinancialModel;
	eyebrow: string;
	onClose: () => void;
	children: ReactNode;
	footer: ReactNode;
}) {
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
		>
			<WideDialogContent eyebrow={eyebrow} title="Review server model import">
				<div className="py-5 text-center">
					<FileJson size={30} className="mb-3 text-primary" />
					<h3 className="text-xl">
						{model.sourcePath.split("/").filter(Boolean).at(-1) ||
							"Waypoint model"}
					</h3>
					<p className="mt-2 text-xs">
						{model.accounts.length} accounts · {model.transactions.length}{" "}
						transactions · {model.checkpoints.length} checkpoints
					</p>
					<p className="mt-2 text-xs">
						{model.evaluations.financialIndependence.length +
							model.evaluations.netWorthThreshold.length +
							model.evaluations.accountBalance.length +
							model.evaluations.transactionFulfillment.length +
							(model.evaluations.cycleFulfillment ?? []).length}{" "}
						evaluations
					</p>
				</div>
				{children}
				<DialogFooter>{footer}</DialogFooter>
			</WideDialogContent>
		</Dialog>
	);
}
