import { afterAll, describe, expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const root = mkdtempSync(join(tmpdir(), "git-sha-"));
afterAll(() => rmSync(root, { recursive: true, force: true }));

const SHA = "0123456789abcdef0123456789abcdef01234567";
const script = join(import.meta.dir, "git-sha.sh");

function sha(files: Record<string, string>): string {
  const dir = mkdtempSync(join(root, "g-"));
  for (const [name, body] of Object.entries(files)) {
    mkdirSync(join(dir, name, ".."), { recursive: true });
    writeFileSync(join(dir, name), body);
  }
  const r = Bun.spawnSync(["sh", script, dir]);
  return r.stdout.toString().trim();
}

describe("scripts/git-sha.sh", () => {
  test("branch ref file", () => {
    expect(sha({ HEAD: "ref: refs/heads/main\n", "refs/heads/main": `${SHA}\n` })).toBe(SHA);
  });
  test("detached HEAD", () => {
    expect(sha({ HEAD: `${SHA}\n` })).toBe(SHA);
  });
  test("packed-refs when the ref file is missing", () => {
    const packed = `# pack-refs\n${SHA} refs/heads/main\n`;
    expect(sha({ HEAD: "ref: refs/heads/main\n", "packed-refs": packed })).toBe(SHA);
  });
  test("unknown without HEAD, with a bad ref or a malformed value", () => {
    expect(sha({})).toBe("unknown");
    expect(sha({ HEAD: "ref: refs/heads/gone\n" })).toBe("unknown");
    expect(sha({ HEAD: "ref: refs/heads/x\n", "refs/heads/x": "nothex\n" })).toBe("unknown");
  });
  test("matches a real repository", () => {
    const repo = mkdtempSync(join(root, "r-"));
    const git = (...a: string[]) =>
      Bun.spawnSync(["git", "-c", "user.name=t", "-c", "user.email=t@t", ...a], { cwd: repo });
    git("init", "-q", "-b", "main");
    git("commit", "-q", "--allow-empty", "-m", "x");
    const head = git("rev-parse", "HEAD").stdout.toString().trim();
    expect(
      Bun.spawnSync(["sh", script, join(repo, ".git")])
        .stdout.toString()
        .trim(),
    ).toBe(head);
  });
});
