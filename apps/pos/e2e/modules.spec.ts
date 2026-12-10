import { readdirSync, readFileSync, statSync } from "node:fs";
import { basename, join } from "node:path";
import { expect, test } from "@playwright/test";

// Text that only the example module's component contains (see src/lib/modules/example/messages.ts).
const MARKER = "Modul contoh aktif";
const BUILD = join(import.meta.dirname, "..", "build");

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? files(path) : [path];
  });
}

const chunksWithMarker = (): string[] =>
  files(join(BUILD, "_app")).filter((f) => f.endsWith(".js") && readFileSync(f, "utf8").includes(MARKER));

test("build: a module's component sits in its own chunk, not in the main bundle", () => {
  const chunks = chunksWithMarker();
  expect(chunks).toHaveLength(1);
  // The page entry names every file it loads up front; the module chunk is not one of them.
  const entry = readFileSync(join(BUILD, "index.html"), "utf8");
  expect(entry).not.toContain(basename(chunks[0] as string));
});

test("a module that is off downloads nothing; turning it on loads it, turning it off hides it", async ({
  page,
}) => {
  const [chunk] = chunksWithMarker();
  const name = basename(chunk as string);
  const requested: string[] = [];
  page.on("request", (request) => requested.push(request.url()));

  await page.goto("/contoh");
  const demo = page.getByTestId("slot-demo");
  await expect(demo.getByRole("button", { name: "Nyalakan modul contoh" })).toBeVisible();
  await page.waitForLoadState("networkidle");
  expect(requested.filter((url) => url.includes(name))).toEqual([]);
  await expect(page.getByTestId("example-module-badge")).toHaveCount(0);

  await demo.getByRole("button", { name: "Nyalakan modul contoh" }).click();
  await expect(page.getByTestId("example-module-badge")).toHaveText(MARKER);
  expect(requested.filter((url) => url.includes(name))).not.toEqual([]);

  await demo.getByRole("button", { name: "Matikan modul contoh" }).click();
  await expect(page.getByTestId("example-module-badge")).toHaveCount(0);
});
