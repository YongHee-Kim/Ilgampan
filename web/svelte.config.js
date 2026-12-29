import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";

export default {
  preprocess: vitePreprocess(),
  // Rejects Svelte 4 syntax such as `export let` and `$:`.
  compilerOptions: { runes: true },
};
