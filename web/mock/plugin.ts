import type { Plugin } from "vite";

/** Serves the mock board in `npm run dev`. Builds and tests never load it. */
export function mockServer(): Plugin {
  return {
    name: "mock-board",
    apply: (_config, env) => env.command === "serve" && !env.isPreview && !process.env.VITEST,
    async configureServer(server) {
      const { createMockHandler } = await import("./server.ts");
      server.middlewares.use(createMockHandler());
    },
  };
}
