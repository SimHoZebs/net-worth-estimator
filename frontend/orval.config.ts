import { defineConfig } from "orval";

// The transport client is hand-maintained in src/api/generated/endpoints.ts.
// Orval remains the schema generator for ./src/api/generated/model only; its
// transport output goes to a cache file that nothing imports or typechecks.
// Keep the contract source in openapi.snapshot.json and refresh it with
// `bun run openapi:refresh` from this directory.
export default defineConfig({
	waypoint: {
		input: "./openapi.snapshot.json",
		output: {
			target: "./node_modules/.cache/orval/waypoint-transport.ts",
			schemas: "./src/api/generated/model",
			client: "fetch",
			httpClient: "fetch",
			baseUrl: "",
			override: {
				// The mutators throw on error statuses; model types describe
				// success responses only.
				fetch: { forceSuccessResponse: true },
			},
		},
	},
});
