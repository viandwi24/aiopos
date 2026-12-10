import adapter from "@sveltejs/adapter-node";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [
    tailwindcss(),
    // adapter-node output, started with `bun ./build/index.js` (svelte-adapter-bun 1.x supports Kit 2 only).
    sveltekit({ adapter: adapter() }),
  ],
});
