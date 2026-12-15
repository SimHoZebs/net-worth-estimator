import { defineConfig } from "orval";

// Orval generates both the model types and the transport client
// (./src/api/generated/endpoints.ts) from the committed OpenAPI snapshot.
// The generated fetch client delegates transport to the waypoint mutators
// in ../waypoint-fetch.ts (scope capture and the error taxonomy stay
// single-sourced there); refresh the snapshot and regenerate with
// `bun run openapi:refresh` from this directory.
export default defineConfig({
	waypoint: {
		input: "./openapi.snapshot.json",
		output: {
			target: "./src/api/generated/endpoints.ts",
			schemas: "./src/api/generated/model",
			client: "fetch",
			httpClient: "fetch",
			baseUrl: "",
			urlEncodeParameters: true,
			override: {
				mutator: {
					path: "@/api/waypoint-fetch.ts",
					name: "waypointGeneratedFetch",
				},
				// The mutators throw on error statuses; model types describe
				// success responses only.
				fetch: { forceSuccessResponse: true },
			},
		},
	},
});
