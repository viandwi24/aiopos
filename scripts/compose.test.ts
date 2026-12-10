import { describe, expect, test } from "bun:test";
import { join } from "node:path";

const file = join(import.meta.dir, "..", "deploy", "staging", "compose.yaml");
const text = await Bun.file(file).text();
// biome-ignore lint/suspicious/noExplicitAny: parsed compose file, shape checked below
const compose = Bun.YAML.parse(text) as any;

describe("deploy/staging/compose.yaml", () => {
  test("seed is a one-off service behind the seed profile", () => {
    const s = compose.services.seed;
    expect(s.profiles).toEqual(["seed"]);
    expect(s.entrypoint).toEqual(["/seed"]);
    expect(s.restart).toBe("no");
    expect(s.depends_on.api.condition).toBe("service_healthy");
    expect(s.environment.APP_ENV).toBe("staging");
    // table owner like the migrations, not the pos_app role
    expect(s.environment.DATABASE_URL).toContain("postgres://pos:");
  });

  test("seed passes every variable the seeder reads, with no default value", () => {
    const env = compose.services.seed.environment;
    const names = [
      "SEED_ACCOUNT_PASSWORD",
      "SEED_PIN_OWNER",
      "SEED_PIN_MANAGER",
      "SEED_PIN_SUPERVISOR",
      "SEED_PIN_CASHIER",
      "SEED_PIN_CASHIER2",
      "SEED_PIN_CASHIER_INACTIVE",
      "SEED_DEVICE_TOKEN",
    ];
    for (const n of names) expect(env[n]).toBe(`\${${n}:-}`);
  });

  test("a variable that only a profile needs is never required (compose reads the whole file)", () => {
    for (const name of ["seed", "web", "pos"]) {
      expect(JSON.stringify(compose.services[name])).not.toContain(":?");
    }
  });

  test("api and db keep running without any profile", () => {
    expect(compose.services.api.profiles).toBeUndefined();
    expect(compose.services.db.profiles).toBeUndefined();
  });
});
