import { afterAll, describe, expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { checkWorkflows } from "./check-workflows";

const roots: string[] = [];
function fixture(files: Record<string, string>): string {
  const root = mkdtempSync(join(tmpdir(), "pos-ci-"));
  roots.push(root);
  for (const [path, body] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), body);
  }
  return root;
}
afterAll(() => {
  for (const r of roots) rmSync(r, { recursive: true, force: true });
});

const good = `name: ci
on:
  pull_request:
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - run: echo ok
`;

describe("check-workflows", () => {
  test("accepts a plain shell workflow, and a repo without workflows", () => {
    expect(checkWorkflows(fixture({ ".gitea/workflows/ci.yml": good })).errors).toEqual([]);
    expect(checkWorkflows(fixture({ "README.md": "x" })).errors).toEqual([]);
  });
  test("rejects bad YAML, missing parts, and uses:", () => {
    const bad = fixture({
      ".gitea/workflows/yaml.yml": "jobs: [unclosed",
      ".gitea/workflows/nojobs.yml": "on: push\n",
      ".gitea/workflows/uses.yml": good.replace("- run: echo ok", "- uses: actions/checkout@v4"),
      ".gitea/workflows/noruns.yml": good.replace("    runs-on: ubuntu-latest\n", ""),
    });
    const files = checkWorkflows(bad).errors.map((e) => e.file);
    expect(files.sort()).toEqual(
      [
        ".gitea/workflows/noruns.yml",
        ".gitea/workflows/nojobs.yml",
        ".gitea/workflows/uses.yml",
        ".gitea/workflows/yaml.yml",
      ].sort(),
    );
  });
});
