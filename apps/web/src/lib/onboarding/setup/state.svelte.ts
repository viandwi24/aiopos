// The state of the quick-setup wizard (CORE-37, ONB-3): reads the saved progress and the business as it is now,
// saves after every step with the version as an optimistic key (a 409 means another device was faster: take its
// answers), runs the plan through the executor, and finishes. The rules live in flow.ts / persist.ts (pure, tested);
// this file only holds state and talks to the network. A PIN is passed straight to the executor's staff call and is
// never stored here, never put in the answers and never logged.
import type { ApiClient } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../../api/problem.js";
import { session } from "../../api/session.svelte.js";
import { AuthApi } from "../../auth/api.js";
import { Reauth } from "../../auth/reauth.svelte.js";
import { fill } from "../../catalog/text.js";
import { uuidv7 } from "../../ids.js";
import { modulesStore } from "../../platform/instance.js";
import { staffProblemText } from "../../staff/errors.js";
import { loadCurrent, type Progress, SetupApi } from "./api.js";
import { applyPlan, type ItemResult } from "./apply/executor.js";
import { createCashier } from "./apply/items/staff.js";
import {
  countsOf,
  effectivePlan,
  enterStep,
  type Powers,
  quickAnswers,
  type StepError,
  stepError,
  visibleSteps,
} from "./flow.js";
import {
  EMPTY_EXTRAS,
  type Extras,
  fromServerAnswers,
  STEP_ORDER,
  stepIndexOf,
  toServerAnswers,
} from "./persist.js";
import { emptyAnswers, normalizeSlug } from "./plan.js";
import { presetOf } from "./subtypes.js";
import type { CurrentState, SetupAnswers, SetupPlan, StepKey } from "./types-plan.js";

export type Source = "register" | "banner" | "settings" | "modules";
export type Phase = "loading" | "error" | "ready" | "applying" | "done" | "left";

const m = messages.setupUi;
const MAX_CASHIERS = 3;

export class SetupWizard {
  phase = $state<Phase>("loading");
  loadError = $state<string | null>(null);
  forbidden = $state(false);
  answers = $state<SetupAnswers>(emptyAnswers());
  extras = $state<Extras>({ ...EMPTY_EXTRAS });
  current = $state<CurrentState | null>(null);
  stepIndex = $state(0);
  error = $state<StepError | null>(null);
  /** Said once in a status line: resumed, or another device changed the answers. */
  notice = $state<string | null>(null);
  saveFailed = $state(false);
  /** Result per plan item id while and after applying. */
  results = $state<Record<string, ItemResult>>({});
  /** The plan that was applied (for the last screen). */
  applied = $state<SetupPlan | null>(null);
  staffBusy = $state(false);
  staffError = $state<string | null>(null);
  /** True when the owner finished with some items failed. */
  partial = $state(false);

  readonly reauth: Reauth;
  readonly setupApi: SetupApi;
  #version = 0;
  #chain: Promise<unknown> = Promise.resolve();
  #stepStarted = Date.now();
  #openedAt = Date.now();
  #source: Source = "banner";

  constructor(
    private readonly client: ApiClient,
    private readonly powers: () => Powers,
  ) {
    this.setupApi = new SetupApi(client, () => session.businessId);
    this.reauth = new Reauth(new AuthApi(client));
  }

  get steps(): StepKey[] {
    return visibleSteps(this.powers());
  }

  get step(): StepKey {
    return this.steps[this.stepIndex] ?? "type";
  }

  get isLast(): boolean {
    return this.stepIndex >= this.steps.length - 1;
  }

  get plan(): SetupPlan | null {
    return this.current ? effectivePlan(this.answers, this.current, this.extras.excluded) : null;
  }

  get failedIds(): string[] {
    return Object.values(this.results)
      .filter((r) => r.status === "failed")
      .map((r) => r.id);
  }

  // ---- opening ----

  async load(source: Source): Promise<void> {
    this.#source = source;
    this.phase = "loading";
    this.loadError = null;
    this.forbidden = false;
    const [progress, now] = await Promise.all([
      this.setupApi.get(),
      loadCurrent(this.client, () => session.businessId),
    ]);
    if (!progress.ok) {
      this.forbidden = progress.problem.status === 403;
      this.#fail(progress.problem);
      return;
    }
    if (!now.ok) {
      this.#fail(now.problem);
      return;
    }
    this.current = now.data;
    this.#version = progress.data.version;
    const resume = progress.data.status === "in_progress";
    if (resume) {
      const saved = fromServerAnswers(progress.data.answers, now.data, progress.data.subtype);
      this.answers = saved.answers;
      this.extras = saved.extras;
      this.stepIndex = Math.min(this.#indexIn(progress.data.step), this.steps.length - 1);
      this.notice = m.resumed;
    } else {
      this.answers = emptyAnswers(now.data);
      this.extras = { ...EMPTY_EXTRAS };
      this.stepIndex = 0;
    }
    this.#enter();
    void this.setupApi.event("setup_opened", { source, resumed: resume });
    this.phase = "ready";
  }

  #fail(problem: { status: number; code: string; detail?: string }): void {
    this.phase = "error";
    this.loadError = problemSentence(problem);
  }

  #indexIn(step: string | null): number {
    const key = STEP_ORDER[stepIndexOf(step)] ?? "type";
    const at = this.steps.indexOf(key);
    return at < 0 ? 0 : at;
  }

  #enter(): void {
    if (!this.current) return;
    this.answers = enterStep(this.step, this.answers, this.current);
    this.#stepStarted = Date.now();
    void this.setupApi.event("setup_step_viewed", { step: this.step, index: this.stepIndex + 1 });
  }

  // ---- moving ----

  /** Called by the step screens when an answer changes. */
  change(update: (a: SetupAnswers) => SetupAnswers): void {
    this.answers = update(this.answers);
    this.error = null;
  }

  next(): void {
    if (!this.current) return;
    const bad = stepError(this.step, this.answers, this.current, this.extras.presetDecided);
    if (bad) {
      this.error = bad;
      return;
    }
    this.#leave(false);
    if (this.isLast) return;
    this.#goTo(this.stepIndex + 1);
  }

  back(): void {
    if (this.stepIndex === 0) return;
    this.#goTo(this.stepIndex - 1);
  }

  skipStep(): void {
    const step = this.step;
    // A skipped step changes nothing for its area: forget what was typed there.
    const skipped = [...new Set([...this.answers.skipped, step])];
    this.answers = { ...this.answers, skipped, ...(step === "modules" ? { modules: {} } : {}) };
    this.#leave(true);
    if (!this.isLast) this.#goTo(this.stepIndex + 1);
  }

  /** "Pakai saran dan selesai": jump to the summary with the defaults of every step. */
  useSuggestions(): void {
    if (!this.current || this.answers.subtype === null) return;
    this.answers = quickAnswers(this.answers, this.current);
    this.#leave(false);
    this.#goTo(this.steps.length - 1);
  }

  #leave(skipped: boolean): void {
    this.error = null;
    if (!skipped)
      this.answers = { ...this.answers, skipped: this.answers.skipped.filter((s) => s !== this.step) };
    void this.setupApi.event("setup_step_completed", {
      step: this.step,
      duration_ms: Math.max(0, Date.now() - this.#stepStarted),
      skipped,
    });
  }

  #goTo(index: number): void {
    this.stepIndex = Math.max(0, Math.min(index, this.steps.length - 1));
    this.notice = null;
    this.#enter();
    this.#save();
  }

  /** Called when the owner chooses a kind. The preset question is asked again for every new kind. */
  chooseType(subtype: SetupAnswers["subtype"]): void {
    if (!this.current || subtype === null) return;
    const changed = presetOf(subtype) !== this.current.preset;
    this.answers = {
      ...this.answers,
      subtype,
      confirmPresetChange: false,
      // Another kind has other cards and defaults; the old ones would be stale.
      selling: null,
      modules: {},
      categories: null,
    };
    this.extras = { ...this.extras, presetDecided: !changed, excluded: [] };
    this.error = null;
    void this.setupApi.event("setup_type_chosen", { subtype, changed_preset: changed });
  }

  decidePreset(change: boolean): void {
    this.answers = { ...this.answers, confirmPresetChange: change };
    this.extras = { ...this.extras, presetDecided: true };
    this.error = null;
  }

  setExcluded(excluded: string[]): void {
    this.extras = { ...this.extras, excluded };
  }

  // ---- saving ----

  #conflicted = false;

  #save(extra: { status?: "dismissed" } = {}): Promise<unknown> {
    const run = async () => {
      const body = {
        version: this.#version,
        answers: toServerAnswers(this.answers, this.extras),
        step: this.step,
        ...(this.answers.subtype ? { subtype: this.answers.subtype } : {}),
        status: extra.status ?? ("in_progress" as const),
      };
      const r = await this.setupApi.save(body);
      this.#conflicted = !r.ok && "conflict" in r;
      if (r.ok) {
        this.#version = r.data.version;
        this.saveFailed = false;
      } else if ("conflict" in r) {
        this.#takeTheirs(r.conflict);
      } else {
        this.saveFailed = true;
      }
    };
    this.#chain = this.#chain.then(run, run);
    return this.#chain;
  }

  /** Another device saved first: its answers win; cashiers made here stay (they exist on the server). */
  #takeTheirs(theirs: Progress): void {
    if (!this.current) return;
    this.#version = theirs.version;
    const saved = fromServerAnswers(theirs.answers, this.current, theirs.subtype);
    const known = new Set(saved.answers.staff.created.map((s) => s.id));
    const mine = this.answers.staff.created.filter((s) => !known.has(s.id));
    const created = [...saved.answers.staff.created, ...mine];
    this.answers = {
      ...saved.answers,
      staff: { mode: created.length > 0 ? "team" : saved.answers.staff.mode, created },
    };
    this.extras = saved.extras;
    if (theirs.status === "in_progress")
      this.stepIndex = Math.min(this.#indexIn(theirs.step), this.steps.length - 1);
    this.notice = m.conflict;
  }

  // ---- leaving ----

  /** "Lewati semuanya": nothing is applied, the status becomes dismissed. */
  async skipAll(): Promise<void> {
    void this.setupApi.event("setup_dismissed", { at_step: this.step });
    await this.#save({ status: "dismissed" });
    if (this.#conflicted) await this.#save({ status: "dismissed" }); // once more with the newer version
    this.phase = "left";
  }

  // ---- staff (step 5): the one step that writes at once ----

  #pendingCashier: { key: string; id: string } | null = null;

  /** Makes one cashier. Returns false when it failed (`staffError` says why). The PIN is not kept anywhere. */
  async addCashier(name: string, pin: string): Promise<boolean> {
    if (this.staffBusy || this.answers.staff.created.length >= MAX_CASHIERS) return false;
    this.staffBusy = true;
    this.staffError = null;
    const api = (await import("./apply/api.js")).realApi();
    // One id per cashier attempt, kept until it succeeds: a retry after a lost response reuses it.
    const key = name.replace(/\s+/g, " ").trim();
    if (this.#pendingCashier?.key !== key) this.#pendingCashier = { key, id: uuidv7() };
    const id = this.#pendingCashier.id;
    let result = await createCashier(api, { name, pin, id });
    if (!result.ok && result.problem.code === "reauth_required" && (await this.reauth.ask())) {
      result = await createCashier(api, { name, pin, id });
    }
    this.staffBusy = false;
    if (!result.ok) {
      this.staffError = staffProblemText(result.problem);
      return false;
    }
    const made = result.data;
    this.#pendingCashier = null;
    this.answers = {
      ...this.answers,
      staff: { mode: "team", created: [...this.answers.staff.created, { id: made.id, name: made.name }] },
    };
    this.notice = fill(m.staff.added, { name: made.name });
    void this.#save();
    return true;
  }

  // ---- applying ----

  async apply(): Promise<void> {
    const plan = this.plan;
    if (!plan || this.phase === "applying") return;
    this.phase = "applying";
    this.applied = plan;
    this.results = {};
    this.partial = false;
    const started = Date.now();
    await this.#run(plan, undefined);
    // `items_total` belongs to /onboarding/complete only; the analytics event rejects fields it does not list.
    const { items_total: _total, ...counts } = countsOf(plan, Object.values(this.results));
    void this.setupApi.event("setup_applied", {
      ...counts,
      duration_ms: Date.now() - started,
    });
    for (const r of Object.values(this.results)) {
      if (r.status === "failed" && r.code && /^[a-z][a-z0-9_.]{0,63}$/.test(r.code)) {
        const item = plan.items.find((i) => i.id === r.id);
        const kind = item?.kind ?? "item";
        void this.setupApi.event("setup_item_failed", { item: kind, code: r.code });
      }
    }
    if (this.failedIds.length === 0) await this.#complete(plan);
    else this.phase = "ready";
  }

  /** Runs only the failed items again ("Coba lagi"). */
  async retry(): Promise<void> {
    const plan = this.applied;
    if (!plan || this.phase === "applying") return;
    this.phase = "applying";
    await this.#run(plan, this.failedIds);
    if (this.failedIds.length === 0) await this.#complete(plan);
    else this.phase = "ready";
  }

  /** "Coba lagi" on the shop address row: swaps in the address the owner typed, then runs the failed items again. */
  async retryWithSlug(itemId: string, slug: string): Promise<void> {
    const plan = this.applied;
    const clean = normalizeSlug(slug);
    if (!plan || clean === "" || this.phase === "applying") return;
    this.applied = {
      ...plan,
      items: plan.items.map((i) =>
        i.id === itemId && i.kind === "module_input" ? { ...i, values: { ...i.values, slug: clean } } : i,
      ),
    };
    await this.retry();
  }

  /** Finishes although some items failed; they can be set up from their own pages. */
  async finishAnyway(): Promise<void> {
    if (this.applied) await this.#complete(this.applied);
  }

  async #run(plan: SetupPlan, only: string[] | undefined): Promise<void> {
    const onItem = (r: ItemResult) => {
      this.results = { ...this.results, [r.id]: r };
    };
    const first = await applyPlan(plan, { onItem, only });
    const stale = first.filter((r) => r.status === "failed" && r.code === "reauth_required").map((r) => r.id);
    // Settings are sensitive: the password may be older than 15 minutes. Ask once, then run those again.
    if (stale.length > 0 && (await this.reauth.ask())) await applyPlan(plan, { onItem, only: stale });
  }

  async #complete(plan: SetupPlan): Promise<void> {
    const counts = countsOf(plan, Object.values(this.results));
    this.partial = counts.items_failed > 0;
    const done = await this.setupApi.complete(counts);
    if (done.ok) this.#version = done.data.version;
    void this.setupApi.event("setup_completed", {
      total_duration_ms: Date.now() - this.#openedAt,
      steps_skipped: this.answers.skipped.length,
    });
    // The menu and the home cards follow the modules that were just switched on.
    void modulesStore.load();
    this.phase = "done";
  }

  get source(): Source {
    return this.#source;
  }
}
