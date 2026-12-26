import js from "@eslint/js";
import prettier from "eslint-config-prettier";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";
import tseslint from "typescript-eslint";

const otherLibraries = ["@mui/*", "@chakra-ui/*", "@mantine/*", "antd", "@radix-ui/*", "radix-ui"];

export default tseslint.config(
  // Kinetic UI's own source is kept as published, so its updates merge cleanly.
  { ignores: ["**/dist/**", "**/*.gen.ts", "**/components/kinetic/**"] },
  js.configs.recommended,
  ...tseslint.configs.recommendedTypeChecked,
  reactHooks.configs.flat.recommended,
  {
    languageOptions: {
      globals: globals.browser,
      parserOptions: { projectService: true },
    },
    rules: {
      "@typescript-eslint/consistent-type-imports": "error",
      "no-console": "error",
    },
  },
  {
    files: ["**/apps/**/*.{ts,tsx}"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            { group: ["@kineticui/*"], message: "Import Kinetic UI from @rehearsal/ui." },
            { group: otherLibraries, message: "Kinetic UI is the only component library." },
            { group: ["@/features/*/*"], message: "Import a feature through its index file." },
          ],
        },
      ],
    },
  },
  {
    files: ["**/apps/*/src/features/**/*.{ts,tsx}"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            { group: ["@kineticui/*"], message: "Import Kinetic UI from @rehearsal/ui." },
            { group: otherLibraries, message: "Kinetic UI is the only component library." },
            {
              group: ["@/features/*", "@/app/*"],
              message: "Features stay independent. Move shared code to a package.",
            },
          ],
        },
      ],
    },
  },
  { files: ["**/*.js"], ...tseslint.configs.disableTypeChecked },
  prettier,
);
