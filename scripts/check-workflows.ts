// Validates .gitea/workflows/*.yml: parses as YAML, has triggers and jobs, and follows the CI policy.
// Policy: no `uses:` steps. Actions are fetched from github.com by default, and CI must run without
// any GitHub service. Steps are plain shell (docs/engineering/ci-cd-and-environments.md section 2).
import { existsSync } from "node:fs";
import { join } from "node:path";
import { type CheckResult, listFiles, read } from "./lib/repo";

const DIR = /^\.gitea\/workflows\/[^/]+\.ya?ml$/;

type Obj = Record<string, unknown>;
const isObj = (v: unknown): v is Obj => typeof v === "object" && v !== null && !Array.isArray(v);

export function checkWorkflows(root: string): CheckResult {
  const r: CheckResult = { name: "workflows", errors: [], warnings: [] };
  if (!existsSync(join(root, ".gitea/workflows"))) return r;
  for (const file of listFiles(root).filter((f) => DIR.test(f))) {
    const err = (message: string): void => {
      r.errors.push({ file, message });
    };
    let doc: unknown;
    try {
      doc = Bun.YAML.parse(read(root, file));
    } catch (e) {
      err(`invalid YAML: ${(e as Error).message}`);
      continue;
    }
    if (!isObj(doc)) {
      err("workflow must be a mapping");
      continue;
    }
    // YAML 1.1 parsers may read the key `on` as boolean true.
    if (!("on" in doc) && !("true" in doc)) err("missing `on:` trigger");
    if (!isObj(doc.jobs) || Object.keys(doc.jobs).length === 0) {
      err("missing `jobs:`");
      continue;
    }
    for (const [id, job] of Object.entries(doc.jobs)) {
      if (!isObj(job)) {
        err(`job ${id} must be a mapping`);
        continue;
      }
      if (!job["runs-on"]) err(`job ${id} has no runs-on`);
      if (!Array.isArray(job.steps) || job.steps.length === 0) {
        err(`job ${id} has no steps`);
        continue;
      }
      for (const [i, step] of job.steps.entries()) {
        const at = `job ${id} step ${i + 1}`;
        if (!isObj(step)) err(`${at} must be a mapping`);
        else if ("uses" in step) err(`${at} uses an action (${String(step.uses)}); use run:`);
        else if (typeof step.run !== "string") err(`${at} has neither run nor uses`);
      }
    }
  }
  return r;
}
