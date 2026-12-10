import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { product } from "@pos/config/product";
import { messages, text } from "./index.js";

function sourceFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? sourceFiles(path) : [path];
  });
}

describe("messages", () => {
  test("the product name comes from config", () => {
    expect(text(messages.public.title)).toBe(`${product.name}`);
  });

  test("the product name is not written in source files (only config has it)", () => {
    const srcDir = join(import.meta.dir, "..", "..");
    const offenders = sourceFiles(srcDir).filter(
      (f) => /\.(ts|svelte|html|css)$/.test(f) && readFileSync(f, "utf8").includes(product.name),
    );
    expect(offenders).toEqual([]);
  });
});
