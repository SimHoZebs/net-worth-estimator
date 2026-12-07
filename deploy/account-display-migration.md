# Account display migration

Stop every API writer and run the shared target-image migration:

```sh
NET_WORTH_ESTIMATOR_DB=/data/waypoint.db /app/migrate.sh
```

The verified candidate-copy body provisions `account_displays`, writes a 1:1 display row for accounts that lack coverage, and leaves grouped loans alone. Runtime and normal setup do not convert accounts or infer relationships.

To make an existing principal and interest pair display as one loan, first run the shared migration, stop every API writer and retain a verified backup. Invoke `backend/scripts/one-time/account-displays/upgrade.py --db PATH --backup BACKUP --link REVIEWED.json` with a reviewed JSON file containing `userId`, `principalId`, `interestId`, `interestScheduleId`, `paymentScheduleId` and `name`. Run separately for each relationship and use a fresh backup destination each time. The tool preserves account and schedule IDs, amounts and history.

The tool rejects calculated payments, custom interest formulas, volatility, annual caps, end dates and inconsistent inclusion. Fixed payments use decimal literals in whole cents without a leading plus sign. The payment needs a non-debt funding account owned by the same user. Verify the result through the ordinary account view after deployment.
