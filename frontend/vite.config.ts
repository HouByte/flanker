import { mkdirSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

const outputDirectory = fileURLToPath(new URL("../internal/webui/dist", import.meta.url));

export default defineConfig({
  plugins: [
    react(),
    {
      name: "preserve-embed-placeholder",
      closeBundle() {
        mkdirSync(outputDirectory, { recursive: true });
        writeFileSync(`${outputDirectory}/.gitkeep`, "");
      },
    },
  ],
  build: {
    outDir: outputDirectory,
    emptyOutDir: true,
  },
  test: {
    environment: "jsdom",
    setupFiles: "./src/test/setup.ts",
    css: {
      include: [/styles\.css/],
    },
  },
});
