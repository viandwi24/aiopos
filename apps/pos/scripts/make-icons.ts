// Renders static/icons/*.svg to the PNG sizes the PWA manifest lists. Run once when the icon changes:
//   bun scripts/make-icons.ts
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { chromium } from "@playwright/test";

const dir = join(import.meta.dir, "..", "static", "icons");
const jobs = [
  { svg: "icon.svg", png: "icon-192.png", size: 192 },
  { svg: "icon.svg", png: "icon-512.png", size: 512 },
  { svg: "icon-maskable.svg", png: "icon-maskable-512.png", size: 512 },
];

const browser = await chromium.launch();
for (const job of jobs) {
  const svg = readFileSync(join(dir, job.svg), "utf8");
  const page = await browser.newPage({ viewport: { width: job.size, height: job.size } });
  await page.setContent(
    `<style>html,body{margin:0;background:transparent}svg{display:block;width:${job.size}px;height:${job.size}px}</style>${svg}`,
  );
  writeFileSync(join(dir, job.png), await page.screenshot({ omitBackground: true }));
  await page.close();
}
await browser.close();
