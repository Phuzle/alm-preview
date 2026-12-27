import js from "@eslint/js"
import reactHooks from "eslint-plugin-react-hooks"
import reactRefresh from "eslint-plugin-react-refresh"
import globals from "globals"
import tseslint from "typescript-eslint"

export default tseslint.config(
  { ignores: ["dist", "node_modules"] },
  {
    files: ["**/*.{ts,tsx}"],
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    languageOptions: { ecmaVersion: 2023, globals: { ...globals.browser, ...globals.node } },
    plugins: { "react-hooks": reactHooks, "react-refresh": reactRefresh },
    rules: {
      ...reactHooks.configs.recommended.rules,
      // Contexts and hooks live in src/lib, components in their own files.
      "react-refresh/only-export-components": ["error", { allowConstantExport: true }],
    },
  },
  {
    // shadcn's generated components export their variants too.
    files: ["src/components/ui/**"],
    rules: { "react-refresh/only-export-components": "off" },
  },
)
