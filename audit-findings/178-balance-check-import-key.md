---
id: 178
title: Reuse the balance-check key in model imports
scope: backend-api-persist
status: implemented
---

Model import and account writes both identify a balance check by its account and exact observation time. Both key helpers produce the same bytes from those inputs, but the import path owns a second implementation.

Replace the two `importCheckpointKey` calls in model import with `checkpointKey` and delete the duplicate helper.

Run `TestImportModelMergesReviewedDocument` in the API integration suite. Verify re-import still recognizes the same observation and preserves its source.

References: `backend/internal/api/model/checkpoints.go:9-14`; `backend/internal/api/model/import_model.go:96-107`; `backend/internal/api/integration/import_model_test.go:71`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
