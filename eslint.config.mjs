import js from "@eslint/js";
import next from "@next/eslint-plugin-next";
import { defineConfig, globalIgnores } from "eslint/config";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

export default defineConfig([
  {
    files: ["**/*.ts", "**/*.tsx"],
    extends: [js.configs.recommended, tseslint.configs.recommended, reactHooks.configs.flat.recommended],
  },
  {
    files: ["apps/{site,staff}/**/*.{ts,tsx}"],
    extends: [next.configs["core-web-vitals"]],
    settings: { next: { rootDir: ["apps/site/", "apps/staff/"] } },
  },
  globalIgnores(["**/.next/**", "**/next-env.d.ts"]),
]);
