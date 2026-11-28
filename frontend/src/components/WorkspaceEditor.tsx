import type { EditorTarget } from "../domain/accountEdits.ts";
import { ExistingTransactionDetail } from "./activity/TransactionDetail.tsx";
import { AccountEditor } from "./editors/AccountEditor.tsx";
import { EvaluationEditor } from "./editors/EvaluationEditor.tsx";
import { AddScheduleDialog } from "./editors/AddScheduleDialog.tsx";
import { AddTransactionDialog } from "./editors/AddTransactionDialog.tsx";

export type { EditorTarget } from "../domain/accountEdits.ts";

/**
 * Account-scoped workspace editor. Existing transactions open the shared
 * TransactionDetail; only new transactions use the create form. Each editor
 * saves straight to the server and closes only after confirmed save.
 */
export function WorkspaceEditor({
	target,
	onClose,
}: {
	target: EditorTarget;
	onClose: () => void;
}) {
	switch (target.kind) {
		case "account":
			return (
				<AccountEditor
					key={target.item?.id ?? "new-account"}
					item={target.item}
					onSaved={onClose}
					onClose={onClose}
				/>
			);
		case "transaction":
			return target.item ? (
				<ExistingTransactionDetail item={target.item} onClose={onClose} />
			) : (
				<AddTransactionDialog
					key="new-transaction"
					onSaved={onClose}
					onClose={onClose}
				/>
			);
		case "schedule":
			return (
				<AddScheduleDialog
					key="new-schedule"
					onSaved={onClose}
					onClose={onClose}
				/>
			);
		case "evaluation":
			return (
				<EvaluationEditor
					key={target.item?.id ?? "new-evaluation"}
					item={target.item}
					onSaved={onClose}
					onClose={onClose}
				/>
			);
	}
}
