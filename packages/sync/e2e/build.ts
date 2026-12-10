// Bundles the browser test page (e2e/page/main.ts) with the real store code. Run before Playwright.
const result = await Bun.build({
  entrypoints: [new URL("./page/main.ts", import.meta.url).pathname],
  outdir: new URL("./.build", import.meta.url).pathname,
  target: "browser",
  format: "esm",
  minify: false,
});
if (!result.success) {
  for (const log of result.logs) process.stderr.write(`${String(log)}\n`);
  process.exit(1);
}
