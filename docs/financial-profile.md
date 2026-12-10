# Financial profile

The **financial profile** is a per-user record beside the financial model.
It is distinct from the identity profile served at `/v1/auth/profile`, which
holds only the display name. The profile holds four fields:

- `city`: the user's current city, or null. The city is a GeoNames record
  (`geonameId`, `name`, `region`, `countryCode`, `country`). The server
  re-derives the name, region, and country from the bundled dataset and
  ignores client-sent text; an unknown `geonameId` is rejected.
- `monthlySavingsGoal`: the goal in dollars for each calendar month. Safe
  Spending splits it across the paychecks dated in the month (see
  [safe-spending](safe-spending.md#paycheck-funding)).
- `statedAnnualIncome`: the annual income the user stated, in dollars, or
  null.
- `onboardedAt`: the RFC3339 UTC instant onboarding finished or was
  skipped, or null. A null stamp is the onboarding gate: the interface
  opens onboarding until the stamp is set, whether the user finished or
  skipped it.

Amounts must be finite and nonnegative. `GET /v1/financial-profile` serves
the stored profile; a user with no stored row reads as city null, goal 0,
stated income null, and no onboarding stamp. `PUT /v1/financial-profile`
fully replaces the stored profile. Both responses carry the same view,
including the likely income below. The read-only kill switch blocks the
PUT like every other write.

The profile describes the person, not the model. Replacing, importing, or
clearing the financial model leaves the stored profile untouched, and a
model refresh carries it with the other per-user documents.

## Likely income

Each profile response also serves a read-only **likely income**: the main
consistent inflow from income detection, with its annualized estimate,
currency, merchant, and cadence. It is income evidence, never planned
income. The server derives it from the stored analysis findings (the
candidate marked `income.main-inflow:annualized`); reading the profile
never runs a new analysis and never writes to the model. Cadence uses the
vocabulary income detection already emits (`weekly`, `biweekly`,
`monthly`, `quarterly`, `annual`).

When no candidate has established repetition, `likelyIncome` is null with
`likelyIncomeUnavailable: "no-evidence"`. When established candidates
carry differing or missing currencies, ranking is withheld the same way
income detection withholds it, and the reason is `"mixed-currencies"`.

## City search and dataset

`GET /v1/cities?q=...&limit=...` searches the bundled GeoNames
`cities15000` dataset (population over 15,000 or a capital). The query is
trimmed and matched as a case- and accent-insensitive prefix on the city
name, ASCII name, and alternate names. Fewer than two runes matches
nothing. The limit defaults to 8 and is clamped to at most 20. Results
rank exact-name matches first, then population descending, then name.

The dataset is one gzipped file embedded in `backend/internal/cities`,
refreshed by `scripts/refresh-cities`. GeoNames data is licensed under
CC BY 4.0; `backend/internal/cities/README.md` records the source date,
attribution, size, and the alternate-name filter.
