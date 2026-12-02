# Net Worth Estimator: Product Intent

This document defines the decisions, knowledge, safeguards, and outcomes the product must support. It deliberately leaves interaction structure and implementation technology open. A future design may satisfy this brief through any interaction model it can justify from the needs described here.

## 1. Product thesis

The Net Worth Estimator helps manage finances, understand the current position, and inspect possible future outcomes.

It answers:

> What do we own and owe, what money has moved, and what should we do next?

Simulation adds a further question: if we continue with the saved model, where does the projection end up, what could prevent that outcome, and which change should we inspect next?

Accounts, recorded transactions, balance checks, and ordinary edits have their own lifecycle. They remain available when a projection is absent, pending, or failed. Only components that need future outcomes depend on simulation. Evidence Analysis runs independently from both bank sync and simulation.

Account names and balances are editable in the account view, not duplicated in settings. A balance edit records a balance check at its exact observation time. The balance check authoritatively resets that account total. Current balance is the latest applicable balance check plus later recorded actual transactions; with no balance check it starts from zero and applies recorded actuals. Unclaimed scheduled guesses do not change it. The product creates no adjustment or correction record from the difference between a balance check and replayed history.

The product turns financial records and assumptions into a defensible decision. It should help the user move from description to understanding to action without requiring the user to operate the calculation machinery or manage a spreadsheet.

A useful answer can establish:

- the current financial position;
- the projection destination;
- the most important uncertainty;
- the first meaningful failure or constraint;
- the date and cause of a goal outcome;
- the effect of changing one planned transaction;
- the evidence behind each important conclusion; and
- the next useful action.

## 2. Audience

### Primary audience: the planner

The primary user is responsible for a long-term financial model. They may be financially literate without being a professional planner. They understand balances, annual spending, dates, growth, and uncertainty but should not need specialist financial terminology to make a decision.

The planner needs to:

- maintain a coherent understanding of current and future finances;
- understand when a goal may be reached;
- evaluate planned spending, debt payments, income, and withdrawals;
- identify the first important constraint before it becomes a crisis;
- separate near-term safe spending from longer-term model constraints when the evidence supports it;
- test assumptions in a what-if without changing saved state;
- understand the consequence of a change before deciding whether to keep it; and
- retain confidence that displayed values reflect the intended source data.

### Secondary audience: the model maintainer

A model maintainer may prepare or repair the model and its source data. This person needs:

- clear source and validation status;
- access to the saved model;
- visibility into errors and incomplete information;
- safe handling of access credentials and read-only sources; and
- enough detail to repair a model that is not producing useful outcomes.

The product's purpose remains the user's financial decision. A technically capable maintainer should not need specialist knowledge of the underlying calculation to use it safely.

### Audience assumptions to validate

The current working hypothesis is a U.S.-oriented planner and a technically capable model maintainer. No user-research record establishes those personas yet.

The product should preserve room for a less technical user. It should not assume a broad consumer audience until onboarding, data portability, and source setup support that audience.

## 3. Jobs to be done

The product must help the user complete these jobs:

| User question                    | Required response                                                                                                                         |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| Where are we now?                | Current net worth, account balances, recorded-versus-modeled status, and data freshness.                                                  |
| What happens if nothing changes? | A projection from the saved model through the selected horizon.                                                                                 |
| How uncertain is that outcome?   | A median and an interpretable range across sampled scenarios when ranges are enabled.                                                     |
| Can we reach our goals?          | Goal outcomes, dates, status, and uncertainty where available.                                                                            |
| What fails first?                | The first underfulfilled transaction or goal, with its date, amount, and limiting constraint.                                                |
| Why does it fail?                | The relevant account, transaction, limit, funding source, or other model constraint.                                                          |
| What is happening soon?          | Cash available, upcoming commitments, replenishment cadence, and a conservative near-term spending assessment when supported by saved state. |
| What is the model made of?       | Accounts, contributions, transfers, planned income, recurring rules, one-time transactions, balance checks, and goal definitions.            |
| What happens if I change this?   | A what-if simulator outcome that can be compared descriptively with the saved state.                                                          |
| Can I trust this?                | Clear separation of recorded facts, assumptions, planned transactions, projections, ranges, goal outcomes, and inferred evidence.            |
| How do I fix or verify it?       | A precise path to the relevant record or assumption, followed by an immediate save for base rows or an explicit promote or discard for a what-if.                                    |

## 4. Core concepts

The product must make these concepts understandable without specialist documentation.

| Concept                     | Meaning                                                                                                                                                                                                                                                                                                                                        |
| --------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Recorded**                | A balance or transaction explicitly supplied by a source or recorded as a balance check. It is evidence of a point-in-time state, not a promise about the future.                                                                                                                                                                                 |
| **Balance check**           | A recorded account total with its exact observation time. Several checks per account per day survive. A balance check authoritatively resets its account; later recorded actuals change that total. |
| **Observed vs current**     | The latest observed total at the as-of cut, with its timestamp, is separate from current balance after later recorded actuals. Source identifies provenance and never changes the reset mathematics. |
| **Schedule**                | A standing instruction that repeats or constrains a transaction associated with an account.                                                                                                                                                                                                                                                            |
| **One-time**                  | A dated single movement into, out of, or between accounts.                                                                                                                                                                                                                                                                                             |
| **Saved model**             | The saved collection of accounts, transactions, balance checks, assumptions, source information, and goal definitions. The base projection runs only off this saved state.                                                                                                                                                                         |
| **What-if**                 | A simulator evaluation that layers hypothetical additions, disables, and modified copies on top of the saved model without changing it. Promoting writes those changes into saved state; discarding removes the what-if instance.                                                                                                              |
| **Projection**              | A calculated future path from the saved model and chosen horizon.                                                                                                                                                                                                                                                                              |
| **Range**                   | A percentile band across sampled scenarios. Its meaning must remain clear without requiring specialist terminology.                                                                                                                                                                                                                            |
| **Evaluation**              | A named question applied to a projection, such as whether a goal is reached, spending is sustainable, or scheduled transactions are fulfilled.                                                                                                                                                                                                          |
| **Funding gaps**            | The default transaction-funding evaluation and its outlook summary.                                                                                                                                                                                                                                                                                 |
| **Financial independence**  | A configurable evaluation combining a minimum-net-worth gate, configured annual-expense coverage, selected funding sources, a withdrawal policy, explicitly selected continuing transactions, a principal policy, and required confidence. Continuing transactions are user-selected and never inferred from labels, categories, identity, or rates. |
| **Evidence analysis**       | An independent inference from transaction-derived external inflows, such as an estimate of transaction-derived net pay. It does not independently verify bank provenance.                                                                                                                                                                              |
| **Comparison**              | A descriptive snapshot of selected measures. It does not store or restore another saved model.                                                                                                                                                                                                                                                 |
| **Safe spending** | Near-term context about cash, commitments, replenishment, and conservative room to spend, available when saved state supports it. It is separate from longer-term structural constraints unless an explicit product rule combines them.                                                                                                                                       |

## 5. Required product knowledge

### 5.1 Current position

The product must establish:

- current net worth;
- account-level balances and identities, with the latest observed total
  (balance plus timestamp) reported separately from current balance after
  later recorded actuals;
- which values are recorded, modeled, planned, deliberately excluded, or inferred;
- the balance-check and source coverage behind the baseline;
- source freshness; and
- validation problems that affect trust.

The as-of cut is the end of the viewed date, or an exact timestamp when
one is given; later events never affect the stated position. The product must not silently substitute old or bundled data when the intended source fails.

### 5.2 Projection outcome

For a selected horizon, the product must establish:

- projection start and end dates;
- projected final net worth;
- major changes over time;
- which accounts contribute to or reduce the path;
- external inflows, external outflows, and internal transfers;
- the boundary between recorded history and modeled future; and
- important dated transactions that affect the path.

The product should explain approximate or derived values rather than presenting them as exact records.

### 5.3 Uncertainty

When ranges are enabled, the product must establish:

- the scenario count;
- the median outcome;
- the selected lower and upper boundaries;
- the assumptions varied across scenarios;
- which conclusions are stable across the range; and
- which conclusions are materially uncertain.

A range represents sampled scenarios, not a guarantee. The midpoint must never be presented as the expected outcome.

### 5.4 Goal outcomes and milestones

The product must establish:

- which goal checks are configured and enabled;
- whether each goal is currently met;
- the first date associated with a goal outcome;
- milestone dates when available;
- the evidence behind each outcome; and
- any uncertainty attached to goal attainment.

The product does not assume that one goal check is always the primary verdict. Selecting a primary diagnosis remains an open product decision.

### 5.5 First material failure

The product must identify the earliest meaningful underfulfilled transaction or goal and establish:

- its date;
- the requested amount;
- the realized amount;
- the relevant account or funding source;
- the binding balance, ceiling, withdrawal limit, or other constraint;
- the downstream consequence; and
- a specific way to inspect or repair the relevant model element.

Near-term safe spending failures and longer-term structural constraints must remain distinguishable unless the product defines an explicit rule for combining them.

The default transaction-funding evaluation behind this section displays as **Funding gaps** (`transactionFulfillment` in storage and the API; the stored default name "Transaction fulfillment" displays as Funding gaps without a data rewrite).

### 5.6 Causal evidence

For every material conclusion, the user must be able to determine:

- which account was involved;
- which transaction, rule, balance check, assumption, or source record was involved;
- requested and realized values where applicable;
- the relevant balance, limit, or constraint;
- the event date;
- the effect on later outcomes; and
- whether the cause was planned, recorded, modeled, or inferred.

A conclusion that cannot be explained must be marked provisional or incomplete rather than presented with false confidence.

### 5.7 Saved model composition and maintenance

The product must support deliberate maintenance of:

- accounts and account bounds;
- recorded one-time transactions;
- scheduled and recurring rules;
- balance checks;
- planned income and income assumptions;
- transfers and external flows;
- goal and evaluation definitions;
- source ownership and read-only status; and
- validation diagnostics.

Every proposed change must be understandable before it is saved or promoted. Saved edits apply immediately and are reversed by a further edit. A removed item must remain distinguishable from a newly added item or an exclusion. Interrupted what-if work survives only as its saved evaluation instance. An interrupted save or promote leaves only completed changes; recovery is to repeat the remainder or re-edit.

### 5.8 Transaction-derived pay evidence

Transaction-derived evidence must answer a narrow question:

> What can be inferred about net pay from the one-time external inflows currently saved?

When evidence is available, the product must establish:

- estimated or typical net pay;
- whether annualization is justified;
- payer and cadence;
- evidence strength;
- transaction-derived and comparable-record counts;
- outliers and exclusions;
- limitations; and
- the supporting and excluded transactions.

Inferred net pay must never be presented as gross salary, used to silently change saved state, or shown without its evidence quality and limitations.

### 5.9 Provenance and data health

The product must distinguish:

- source- or balance-check-backed from modeled;
- saved from what-if;
- current from stale;
- validated from invalid;
- read-only from writable;
- complete from partial;
- sourced from manually entered; and
- confirmed from provisional.

Useful provenance includes:

- source identity;
- last successful load or synchronization;
- balance-check and source-record coverage;
- validation diagnostics;
- model and income-source revision;
- calculation status; and
- evidence limitations.

Provenance must remain available whenever a user questions a material value.

## 6. Safe experimentation and comparison

The simulation lifecycle is:

```text
saved model → what-if simulator → evaluated consequence → compare → promote or discard
```

The base projection runs only off saved rows. Draft keystrokes never issue backend queries. Components that need a projection request the updated result; record-only views do not start one. A what-if must remain visibly distinct from saved state. Promoting writes the what-if changes into saved state; discarding removes the what-if instance.

A comparison is useful when it answers:

> What changed in the displayed measures?

The product must establish:

- which measures are being compared;
- which state is current;
- which what-if scenario is associated with the evaluated state;
- the horizon, source, and relevant assumptions;
- whether the compared contexts are sufficiently comparable; and
- that the comparison is descriptive rather than causal proof.

A comparison must not imply that it stores or restores another saved model.

## 7. Product principles

### Lead with the decision

A user should be able to identify the current position, projection destination, major uncertainty, important risk, and next useful action without first interpreting calculation machinery.

### Preserve a path to evidence

A headline value is useful only when its basis remains understandable. Important conclusions must be inspectable to the relevant account, transaction, balance check, goal definition, scenario assumption, or evidence item.

### Separate certainty from inference

The product must visibly distinguish:

- recorded balances and transactions;
- source-provided or user-provided assumptions;
- planned transactions;
- projections;
- ranges derived from sampled scenarios;
- goal outcomes; and
- transaction-derived inferences.

### Use plain outcomes and preserve depth

Primary language should describe outcomes such as “projection,” “range,” “shortfall,” “net pay,” “planned transaction,” and “goal.” Specialist detail remains available when it helps the user evaluate, modify, or understand a conclusion.

Explanation should be progressive:

1. establish the conclusion;
2. provide a short reason or status;
3. reveal detailed evidence or record-level context when useful.

### Minimize interpretation effort

The product should perform as much organization, comparison, association, and contextualization as practical so the user does not need to reconstruct those relationships mentally.

The product should favor recognition over unnecessary reading, structure over repeated explanation, appropriate visualization over narration, and outcomes over internal machinery. Text remains necessary where precision, ambiguity, accessibility, or unfamiliar concepts require it.

### Make state visible

The user should never need to guess whether an outcome belongs to saved state, a what-if scenario, a previous evaluation, or a calculation still in progress.

### Keep capability failures local

Financial records are authoritative inputs, not simulation outputs. Account details and recorded activity load independently from projected activity. Projection errors and retries belong to the components that request a projection. A failed evaluation must not prevent unrelated financial maintenance; edits must still preserve valid references between records.

### Optimize repeated understanding

The product should become faster to interpret as the user learns its conventions. Repeated actions and concepts should not require the user to reread instructions after every use.

### Never manufacture certainty

Exact-looking values are acceptable when their basis is known. Approximations must be labeled. Evidence quality must remain visible. A useful statement is more valuable than a precise statement with an unclear basis.

## 8. State and recovery requirements

The product must handle these states coherently regardless of interaction structure:

- loading;
- source failure;
- validation failure;
- projection failure;
- calculation updating;
- range calculation updating;
- provisional outcome;
- stale outcome;
- read-only source;
- what-if scenario;
- failed save; and
- successful save.

Every material state must communicate:

- what is known;
- what is uncertain;
- whether saved data is affected;
- whether work is still running; and
- the most specific useful next action.

Recovery must be actionable rather than generic.

## 9. Accessibility and communication requirements

Any future interaction design must:

- work with keyboard input and assistive technology;
- remain understandable at different display sizes;
- avoid color as the sole carrier of meaning;
- preserve exact values in accessible form;
- provide text equivalents for spatial or visual information;
- respect reduced-motion preferences;
- maintain predictable focus and state announcements; and
- offer specific, plain-language recovery guidance.

These requirements constrain quality and inclusion. They do not prescribe a particular layout or component structure.

## 10. Boundaries and non-goals

The product is not intended to become:

- a full double-entry accounting ledger;
- a bank-connection management console;
- a tax or legal advice product;
- an automated investment or trading system;
- a professional advisor or client workspace beyond group sharing;
- a specialist-facing calculation laboratory that exposes internal model machinery;
- an institutional portfolio manager;
- a multi-currency reporting platform; or
- a place where multiple alternative models are silently stored and restored.

The product should keep authoritative financial data separate from what-if scenarios and should not expose internal calculation machinery as the primary experience.

A source integration may support the model-maintainer workflow, but source availability alone does not justify a general financial-operations product.

## 11. Success criteria

The product is aligned with this intent when a user can:

- state the current position, projected future position, and most important uncertainty;
- identify the first meaningful failure and its cause;
- distinguish recorded, planned, modeled, and inferred information;
- understand whether an outcome is saved, what-if, provisional, stale, or incomplete;
- trace a material conclusion to supporting records;
- test a change safely and compare the consequence under a known context;
- distinguish near-term safe spending from longer-term structural constraints;
- recover from invalid data or failed calculation with a specific next step;
- inspect the evidence and limitations behind transaction-derived inference; and
- complete the primary decisions with assistive technology and at different display sizes.

Feature count is not a product goal. Trustworthy understanding and deliberate action are the goals.

## 12. Open product decisions

The product does not settle the following questions. An open question does not
authorize removing a shipped capability; it requires an explicit decision.

- Is this primarily a personal planning tool, or should it support a less technical self-service audience?
- Should model and source onboarding be part of the product experience?
- Which goal check or diagnosis should receive primary emphasis when several are configured?
- What rule, if any, should combine near-term safe spending constraints and longer-term structural constraints?
- Should safe spending become a reusable concept or remain a personal extension?
- How much record-level evidence should be available for transaction-derived inference?
- How many what-if scenarios should persist, and should comparisons ever become durable records?
- Which approximation labels are acceptable for debt payoff and other derived dates?
- What level of scenario detail is useful without overwhelming the user?
- What future audiences, currencies, structures, or privacy requirements should shape the product?
- Which interaction architecture best minimizes interpretation effort while preserving the product contracts above?

The observed-vs-current question above is settled: the product reports the
latest observed total and timestamp separately from current balance. A
balance check resets its account; later recorded actuals apply once in
chronological order. No previous-balance reconstruction, adjustment, or
balance check correction is product data.

Until these decisions are made, the product should prefer explicit labels, conservative claims, reversible actions, and freedom from structural assumptions.
