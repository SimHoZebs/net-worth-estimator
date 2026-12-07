# Import, export and model setup

Alex can begin with an empty private workspace by adding a checking account, recording its opening balance, and adding the dates for expected pay and bills. Those accounts, observed balances, transactions, schedules, and other saved planning choices make up the **financial model**. Alex can also submit a reviewed model file to populate or revise the workspace.

## Work with a model document

The server's model read returns a JSON document under the signed-in user's scope. Saving the model portion gives Alex a file to review or submit for import. It is a copy of the model, not a full database backup: bank credentials, receipt images, and saved projection results are kept separately.

The workspace recovery screen can review a file before submission; the import operation itself is also available through the server API. The document describes the intended model as a whole. To add a schedule without dropping existing authored rows, retain those rows in the document or use the schedule editor for the single change. The server compares the reviewed model with the saved one, applies row changes and orders the lists as specified. For existing rows it preserves server-owned facts such as transaction origin, bank settlement state and transaction execution order. Linked accounts cannot be omitted, and normal row protections still apply to bank-owned records.

The app checks the proposed result before writing. For example, a schedule referring to an account that the proposed model does not contain produces an issue. Errors block the import; warnings can accompany a save. A storage error after writes begin can leave some rows applied because each row write commits separately. The client reloads saved state rather than assuming the original or requested model is intact.

![The reviewed file and saved model produce a proposed model. Validation errors stop it before writes; otherwise the server applies row changes and list order.](diagrams/import-export-and-setup.svg)

## Set up one part of the plan at a time

The account and schedule forms save the same model rows an import describes. The loan form handles an account that needs separate principal and interest together. Schedule recipes help build calculated amounts such as a savings transfer based on a paycheck or an employer match. A recipe referencing another schedule uses the most recent amount that schedule actually produced. Copying a schedule's timing is optional and does not guarantee the two rules apply in the intended order; execution priority provides that control.

| Behavior | Code |
| --- | --- |
| Model read and import | `GET /v1/financial-model`, `backend/internal/api/model/import_model.go`, `backend/internal/store/applyplan.go` |
| File review | `frontend/src/app/ServerWorkspaceRecovery.tsx`, `frontend/src/components/imports/ModelImportPreview.tsx` |
| Calculated amounts | `backend/internal/amountrecipes`, `backend/internal/domain/amount_specs.go` |
