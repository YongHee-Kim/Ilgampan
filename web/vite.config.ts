import { svelte } from "@sveltejs/vite-plugin-svelte";
import { svelteTesting } from "@testing-library/svelte/vite";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig } from "vitest/config";
import { mockServer } from "./mock/plugin.ts";

export default defineConfig({
  plugins: [tailwindcss(), svelte(), svelteTesting(), mockServer()],
  server: { host: "127.0.0.1", fs: { allow: [".."] } }, // The user guide is in docs.
  build: { outDir: "dist", emptyOutDir: true },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.ts", "mock/**/*.test.ts"],
  },
});
