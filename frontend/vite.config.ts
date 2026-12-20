import { defineConfig } from "vitest/config";

export default defineConfig(({ mode }) => ({
  build:
    mode === "windowcheck"
      ? {
          // The Markdown the window check draws in the real page
          // (src/test/windowcheck.tsx). Only the window check step builds it,
          // into a folder of its own under bin/, and it never ships.
          lib: { entry: "src/test/windowcheck.tsx", formats: ["es" as const], fileName: () => "markdown.js" },
          // The folder the step names (windowCheckPage in build/steps.go), so
          // that a build by hand empties that folder and never dist.
          outDir: "../bin/windowcheck-page",
          emptyOutDir: true,
          target: "es2022",
          assetsInlineLimit: 0,
        }
      : {
          outDir: "dist",
          emptyOutDir: true,
          target: "es2022",
          // The window's policy allows no data: address, so no asset is inlined.
          assetsInlineLimit: 0,
        },
  // A library build leaves process.env alone, which React reads, and the page has none.
  define: mode === "windowcheck" ? { "process.env.NODE_ENV": JSON.stringify("production") } : {},
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test/setup.ts"],
    restoreMocks: true,
  },
}));
