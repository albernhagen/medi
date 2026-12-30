import js from "@eslint/js";
import tseslint from "typescript-eslint";

export default tseslint.config(
  {
    // eslint.preset.js is a managed baseline file (AI-497), not yet adopted here.
    ignores: [
      "**/dist/**",
      "**/node_modules/**",
      "**/.next/**",
      "**/next-env.d.ts",
      "infra/**",
      "eslint.preset.js",
      // MapLibre's worker, copied from the package before each build (MEDI-516).
      "apps/web/public/maplibre-gl-worker.mjs",
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["scripts/**/*.mjs"],
    languageOptions: { globals: { process: "readonly" } },
  },
);
