import babel from "@rolldown/plugin-babel";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import tailwindcss from "@tailwindcss/vite";
import react, { reactCompilerPreset } from "@vitejs/plugin-react";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

export default defineConfig({
	plugins: [
		// The router plugin must come before the React plugin: it generates
		// the route tree and splits route chunks. The Babel plugin must stay
		// after both: it and the router plugin are enforce "pre", so array
		// order is transform order and splitting must run on source before
		// compilation.
		tanstackRouter({ target: "react", autoCodeSplitting: true }),
		react(),
		// The React Compiler runs through the official Babel preset from the
		// React plugin README. Babel stays on 7 because on Babel 8 the
		// compiler silently skips compilation for affected components at
		// the default threshold (build stays green, coverage drops 910 to
		// 855 files); re-enumerate when a compiler release supports Babel
		// 8. The ^7.29.0 pin in package.json is the guard.
		babel({ presets: [reactCompilerPreset()] }),
		tailwindcss(),
	],
	resolve: {
		alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
	},
	publicDir: "public",
	build: {
		rollupOptions: {
			output: {
				// Rolldown accepts only the function form. Keep the framework,
				// query, and validator libraries in their own chunks so a
				// page that uses one never pays for the others. The router
				// runtime and the chart library get their own chunks too: every
				// route imports the router, and charts stay off the entry path.
				manualChunks: (id: string) => {
					if (/node_modules\/react(-dom)?\//.test(id)) return "react";
					if (id.includes("node_modules/@tanstack/react-query/"))
						return "query";
					if (id.includes("node_modules/zod/")) return "zod";
					if (
						id.includes("node_modules/@tanstack/react-router/") ||
						id.includes("node_modules/@tanstack/router-core/")
					)
						return "router";
					if (id.includes("node_modules/@tanstack/charts/")) return "charts";
				},
			},
		},
	},
	server: {
		port: 5178,
		strictPort: true,
		allowedHosts: process.env.TRAFORO_URL
			? [new URL(process.env.TRAFORO_URL).hostname]
			: [],
		fs: { strict: true },
		proxy: {
			"/v1": {
				target:
					process.env.NET_WORTH_ESTIMATOR_BACKEND ?? "http://127.0.0.1:8787",
			},
		},
	},
	preview: { port: 4178, strictPort: true },
});
