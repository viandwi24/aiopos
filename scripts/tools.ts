// Installs pinned helper binaries into .tools/bin (gitignored), without sudo.
// Usage: bun scripts/tools.ts gitleaks|sqlc
import { chmodSync, existsSync, mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

export const GITLEAKS_VERSION = "8.30.1";
export const SQLC_VERSION = "1.30.0";
// sqlc publishes no checksums file, so the sha256 of each release archive is pinned here
// (taken from github.com/sqlc-dev/sqlc/releases/tag/v1.30.0, downloaded twice, same hash).
export const SQLC_SHA256: Record<string, string> = {
  linux_amd64: "468aecee071bfe55e97fcbcac52ea0208eeca444f67736f3b8f0f3d6a106132e",
  linux_arm64: "dd9ab43b022ba3b3402054f99d7ae6e5efea33c949e869c3c66b214415e0c82d",
  darwin_amd64: "eb065ca44f02a9500f8e51cb63594a6bbd2486af04d18c0f81efadf7eadf5e29",
  darwin_arm64: "ff18793b97715d08dde364446f43082a06da87b7797b9ec79ef2b31aeb0894e5",
};
const root = new URL("..", import.meta.url).pathname;
const binDir = join(root, ".tools", "bin");

const sha256 = (data: Uint8Array): string => new Bun.CryptoHasher("sha256").update(data).digest("hex");

async function get(url: string): Promise<Uint8Array> {
  const res = await fetch(url);
  if (!res.ok) throw new Error(`${url}: HTTP ${res.status}`);
  return new Uint8Array(await res.arrayBuffer());
}

async function installGitleaks(): Promise<void> {
  const target = join(binDir, "gitleaks");
  if (existsSync(target)) {
    const v = Bun.spawnSync([target, "version"]).stdout.toString().trim();
    if (v.includes(GITLEAKS_VERSION)) return console.log(`gitleaks ${v} already installed`);
  }
  const os = { linux: "linux", darwin: "darwin" }[process.platform as string];
  const arch = { x64: "x64", arm64: "arm64" }[process.arch as string];
  if (!os || !arch) throw new Error(`unsupported platform ${process.platform}/${process.arch}`);
  const base = `https://github.com/gitleaks/gitleaks/releases/download/v${GITLEAKS_VERSION}`;
  const name = `gitleaks_${GITLEAKS_VERSION}_${os}_${arch}.tar.gz`;
  const [archive, sums] = await Promise.all([
    get(`${base}/${name}`),
    get(`${base}/gitleaks_${GITLEAKS_VERSION}_checksums.txt`),
  ]);
  const line = new TextDecoder()
    .decode(sums)
    .split("\n")
    .find((l) => l.endsWith(` ${name}`));
  if (!line || line.split(/\s+/)[0] !== sha256(archive)) throw new Error(`checksum mismatch for ${name}`);
  const tmp = mkdtempSync(join(tmpdir(), "gitleaks-"));
  try {
    await Bun.write(join(tmp, name), archive);
    const r = Bun.spawnSync(["tar", "-xzf", name, "gitleaks"], { cwd: tmp });
    if (r.exitCode !== 0) throw new Error(`tar failed: ${r.stderr.toString()}`);
    mkdirSync(binDir, { recursive: true });
    await Bun.write(target, Bun.file(join(tmp, "gitleaks")));
    chmodSync(target, 0o755);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
  console.log(`installed gitleaks ${GITLEAKS_VERSION} to .tools/bin/gitleaks`);
}

async function installSqlc(): Promise<void> {
  const target = join(binDir, "sqlc");
  if (existsSync(target)) {
    const v = Bun.spawnSync([target, "version"]).stdout.toString().trim();
    if (v === `v${SQLC_VERSION}`) return console.log(`sqlc ${v} already installed`);
  }
  const os = { linux: "linux", darwin: "darwin" }[process.platform as string];
  const arch = { x64: "amd64", arm64: "arm64" }[process.arch as string];
  if (!os || !arch) throw new Error(`unsupported platform ${process.platform}/${process.arch}`);
  const name = `sqlc_${SQLC_VERSION}_${os}_${arch}.tar.gz`;
  const archive = await get(`https://github.com/sqlc-dev/sqlc/releases/download/v${SQLC_VERSION}/${name}`);
  if (sha256(archive) !== SQLC_SHA256[`${os}_${arch}`]) throw new Error(`checksum mismatch for ${name}`);
  const tmp = mkdtempSync(join(tmpdir(), "sqlc-"));
  try {
    await Bun.write(join(tmp, name), archive);
    const r = Bun.spawnSync(["tar", "-xzf", name, "sqlc"], { cwd: tmp });
    if (r.exitCode !== 0) throw new Error(`tar failed: ${r.stderr.toString()}`);
    mkdirSync(binDir, { recursive: true });
    await Bun.write(target, Bun.file(join(tmp, "sqlc")));
    chmodSync(target, 0o755);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
  console.log(`installed sqlc ${SQLC_VERSION} to .tools/bin/sqlc`);
}

if (import.meta.main) {
  const tool = process.argv[2];
  if (tool === "gitleaks") await installGitleaks();
  else if (tool === "sqlc") await installSqlc();
  else {
    console.error("usage: bun scripts/tools.ts gitleaks|sqlc");
    process.exit(2);
  }
}
