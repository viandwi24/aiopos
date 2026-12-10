import adapter from "@sveltejs/adapter-static";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig, type Plugin } from "vite";
import { iconName, rewriteIcon } from "./src/phosphor-weights.ts";

// These three variables exist only so the e2e test can build two "deploys" side by side
// (e2e/sw-update.spec.ts). A normal build sets none of them.
const { APP_VERSION, BUILD_DIR, KIT_OUT_DIR } = process.env;

function phosphorWeights(): Plugin {
  return {
    name: "pos-phosphor-weights",
    enforce: "pre",
    transform(code, id) {
      const name = iconName(id, code);
      return name ? { code: rewriteIcon(code, name), map: null } : null;
    },
  };
}

export default defineConfig({
  plugins: [
    phosphorWeights(),
    tailwindcss(),
    sveltekit({
      // Offline-first SPA: one fallback page serves every route. Capacitor loads the same build.
      adapter: adapter({ pages: BUILD_DIR ?? "build", fallback: "index.html", precompress: false }),
      // The worker is registered by hand (src/lib/update) so the app can offer the update to the cashier.
      serviceWorker: { register: false },
      ...(APP_VERSION ? { version: { name: APP_VERSION } } : {}),
      ...(KIT_OUT_DIR ? { outDir: KIT_OUT_DIR } : {}),
    }),
  ],
});
