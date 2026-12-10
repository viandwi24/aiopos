// Test setup for packages/ui: a browser-like DOM (happy-dom) and a loader that compiles .svelte files,
// so components mount in `bun test` without a bundler.

import { join } from "node:path";
import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { plugin } from "bun";
import { compile } from "svelte/compiler";

GlobalRegistrator.register();

plugin({
  name: "svelte",
  setup(build) {
    build.onLoad({ filter: /\.svelte$/ }, async ({ path }) => {
      const source = await Bun.file(path).text();
      const { js } = compile(source, { filename: path, generate: "client", dev: false });
      // Packages ship .svelte files behind the "svelte" export condition, which bun does not set:
      // point phosphor icons at their files directly.
      const phosphor = join(import.meta.dir, "..", "node_modules", "phosphor-svelte", "lib");
      const code = js.code.replace(/(["'])phosphor-svelte\/lib\/(\w+)\1/g, `"${phosphor}/$2.svelte"`);
      return { contents: code, loader: "js" };
    });
  },
});
