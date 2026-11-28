---
id: 170
title: Use one argument parser for dev commands
scope: deploy-build-test
status: implemented
---

Seven dev command modules each export an identical pass-through to Node's `parseArgs` using the shared dev option table. Each wrapper is called only by its own entry point. `check` inlines the same parser options.

Put the one shared `parseArgs` call next to the existing dev option table and use it from all eight entry points. Keep command-specific validation in the command modules.

Run `node --test dev/*.test.mjs` and compare which flags are accepted by both direct and dispatcher invocation.

References: `dev/lib/args.mjs:1-19`; `dev/main.mjs:22-28`; `dev/setup.mjs:30-32`; `dev/refresh-db.mjs:15-17`; `dev/publish-sample.mjs:15-17`; `dev/seed.mjs:18-20`; `dev/demo.mjs:13-15`; `dev/ps-all.mjs:12-14`; `dev/check.mjs:32-37`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
