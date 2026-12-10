<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import { onDestroy } from "svelte";
import { fill } from "#lib";
import { PIN_ARGON, RUNS, type WorkerOut } from "#lib/bench/pin-bench.js";
import { type Summary, summarize } from "#lib/bench/stats.js";
import { bench } from "#lib/messages/bench.js";
import { version } from "$app/env";

const m = bench;

type Phase = "idle" | "running" | "done" | "failed";
let phase = $state<Phase>("idle");
let progress = $state(0);
let reason = $state("");
let summary = $state<Summary | null>(null);
let warmupMs = $state(0);
let correct = $state(true);
let worker: Worker | null = null;

const supported = typeof Worker !== "undefined";
// deviceMemory exists in Chromium only.
const memory = (navigator as Navigator & { deviceMemory?: number }).deviceMemory;
const ms = (value: number): string => fill(m.result.ms, { value: Math.round(value) });

const verdict = $derived(
  summary === null
    ? ""
    : summary.median < 200
      ? m.result.verdict.fine
      : summary.median < 1000
        ? m.result.verdict.slow
        : m.result.verdict.tooSlow,
);

function stop(): void {
  worker?.terminate();
  worker = null;
}

function start(): void {
  stop();
  phase = "running";
  progress = 0;
  summary = null;
  worker = new Worker(new URL("./pin-bench.worker.ts", import.meta.url), { type: "module" });
  worker.onmessage = (event: MessageEvent<WorkerOut>) => {
    const out = event.data;
    if (out.type === "progress") progress = out.done;
    else if (out.type === "done") {
      summary = summarize(out.timesMs);
      warmupMs = out.warmupMs;
      correct = out.correct;
      phase = "done";
      stop();
    } else {
      reason = out.message;
      phase = "failed";
      stop();
    }
  };
  worker.onerror = (event) => {
    reason = event.message || "worker";
    phase = "failed";
    stop();
  };
  worker.postMessage({ type: "run", runs: RUNS });
}

onDestroy(stop);
</script>

<svelte:head>
  <title>{m.title}</title>
  <meta name="robots" content="noindex" />
</svelte:head>

<main class="mx-auto grid max-w-xl gap-4 p-6" data-testid="bench-pin">
  <h1 class="text-[26px] font-medium tracking-[-0.6px]">{m.title}</h1>
  <p class="text-foreground-2">{m.lead}</p>
  <p class="text-foreground-2">{m.steps}</p>

  {#if !supported}
    <p role="alert" data-testid="bench-unsupported">{m.noWorker}</p>
  {:else}
    <div>
      <Button onclick={start} disabled={phase === "running"} data-testid="bench-start">
        {phase === "done" || phase === "failed" ? m.again : m.start}
      </Button>
    </div>
  {/if}

  {#if phase === "running"}
    <p role="status" data-testid="bench-progress">{fill(m.running, { done: progress, total: RUNS })}</p>
  {/if}

  {#if phase === "failed"}
    <p role="alert" data-testid="bench-failed">{fill(m.failed, { reason })}</p>
  {/if}

  {#if phase === "done" && summary}
    <section class="grid gap-2" data-testid="bench-result" aria-label={m.result.title}>
      <h2 class="text-lg font-medium">{m.result.title}</h2>
      <dl class="num grid grid-cols-[1fr_auto] gap-x-4 gap-y-1">
        <dt>{m.result.median}</dt><dd data-testid="bench-median">{ms(summary.median)}</dd>
        <dt>{m.result.p95}</dt><dd data-testid="bench-p95">{ms(summary.p95)}</dd>
        <dt>{m.result.min}</dt><dd data-testid="bench-min">{ms(summary.min)}</dd>
        <dt>{m.result.max}</dt><dd data-testid="bench-max">{ms(summary.max)}</dd>
        <dt>{m.result.warmup}</dt><dd>{ms(warmupMs)}</dd>
        <dt>{m.result.runs}</dt><dd>{summary.runs}</dd>
      </dl>
      <p data-testid="bench-verdict">{verdict}</p>
      <p>{correct ? m.result.ok : m.result.mismatch}</p>
    </section>
  {/if}

  <section class="grid gap-1 text-[13px] text-foreground-2" data-testid="bench-device">
    <h2 class="text-[15px] font-medium text-foreground">{m.device.title}</h2>
    <p>{fill(m.device.params, { m: PIN_ARGON.m, t: PIN_ARGON.t, p: PIN_ARGON.p })}</p>
    <p>{m.device.agent}: {navigator.userAgent}</p>
    <p>{m.device.cores}: {navigator.hardwareConcurrency ?? m.device.unknown}</p>
    <p>{m.device.memory}: {memory ?? m.device.unknown}</p>
    <p>{m.device.build}: {version}</p>
  </section>
</main>
