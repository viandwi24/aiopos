<script lang="ts">
// Kampanye baru in three steps: Segmen (who, with a live count) > Pesan (text and how to send) > Kirim (now or later).
// Nothing is sent until the last button; the server makes the recipients and only opted-in customers are in them.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { onMount } from "svelte";
import { messages } from "#lib";
import { session } from "../api/session.svelte.js";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { type BroadcastApi, broadcastProblemText } from "./api.js";
import {
  emptySegmentForm,
  futureInstant,
  previewText,
  type SegmentForm,
  sampleMessage,
  segmentOf,
} from "./pure.js";

let { api, ondone }: { api: BroadcastApi; ondone: (id: string) => void } = $props();
const w = messages.broadcast.wizard;

type Step = "segment" | "message" | "send";
let step = $state<Step>("segment");
let form = $state<SegmentForm>({ ...emptySegmentForm });
let name = $state("");
let body = $state("");
let mode = $state<"manual" | "mock">("manual");
let when = $state<"now" | "later">("now");
let at = $state("");
let providerReady = $state(false);
let preview = $state<{ eligible: number; matching: number } | null>(null);
let previewing = $state(false);
let errors = $state<Record<string, string>>({});
let formError = $state<string | null>(null);
let busy = $state(false);
let run = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
const campaignId = uuidv7(); // one campaign per wizard: a retry of "Kirim" never makes a second one

onMount(async () => {
  const s = await api.summary();
  if (s.ok) providerReady = s.data.provider_ready;
  void recount();
});

const segment = $derived(segmentOf(form));

async function recount() {
  const seg = segmentOf(form);
  if (!seg.ok) {
    preview = null;
    return;
  }
  const mine = ++run;
  previewing = true;
  const r = await api.preview(seg.segment);
  if (mine !== run) return;
  previewing = false;
  preview = r.ok ? r.data : null;
  if (!r.ok) formError = broadcastProblemText(r.problem);
}

function changed() {
  clearTimeout(timer);
  timer = setTimeout(() => void recount(), 250);
}

function next() {
  formError = null;
  const bad: Record<string, string> = {};
  if (step === "segment") {
    if (!segment.ok) bad[segment.field] = segment.field === "days" ? w.badDays : w.badSpend;
    errors = bad;
    if (Object.keys(bad).length === 0) step = "message";
  } else if (step === "message") {
    const n = [...name.trim()].length;
    const b = [...body.trim()].length;
    if (n < 1 || n > 80) bad.name = w.badName;
    if (b < 1 || b > 1000) bad.body = w.badBody;
    errors = bad;
    if (Object.keys(bad).length === 0) step = "send";
  }
}

async function submit() {
  if (busy || !segment.ok) return;
  formError = null;
  let scheduled: string | null = null;
  if (when === "later") {
    scheduled = futureInstant(at, new Date());
    if (!scheduled) {
      errors = { at: w.badWhen };
      return;
    }
  }
  busy = true;
  const created = await api.create({
    id: campaignId,
    name: name.trim(),
    body: body.trim(),
    segment: segment.segment,
    mode,
    ...(scheduled ? { scheduled_at: scheduled } : {}),
  });
  if (!created.ok) {
    busy = false;
    formError = broadcastProblemText(created.problem);
    return;
  }
  const sent = await api.send(campaignId);
  busy = false;
  if (!sent.ok) {
    formError = broadcastProblemText(sent.problem);
    return;
  }
  toast.success(when === "later" ? messages.broadcast.status.scheduled : messages.broadcast.result.started);
  ondone(campaignId);
}

const steps = [
  { value: "segment" as const, label: w.steps.segment },
  { value: "message" as const, label: w.steps.message },
  { value: "send" as const, label: w.steps.send },
];
const area =
  "min-h-28 w-full rounded-md border border-input bg-card px-3 py-2 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
const input =
  "h-9 w-full rounded-md border border-input bg-card px-3 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<div class="grid max-w-2xl content-start gap-4" data-testid="broadcast-wizard">
  <SegmentedControl size="compact" label={w.steps.label} options={steps} value={step} onchange={() => {}} testid="broadcast-steps" />
  {#if formError}
    <Alert variant="destructive" role="alert"><AlertDescription>{formError}</AlertDescription></Alert>
  {/if}

  {#if step === "segment"}
    <p class="text-[14px] text-foreground-2">{w.segmentLead}</p>
    <fieldset class="grid gap-2">
      <legend class="mb-1 text-[13px] font-medium">{w.filters.visit}</legend>
      {#each [["any", w.filters.visitAny], ["within", w.filters.visitWithin], ["not", w.filters.visitNot]] as [value, label] (value)}
        <label class="flex items-center gap-2 text-[14px]">
          <input type="radio" name="visit" {value} bind:group={form.visit} onchange={changed} data-testid={`visit-${value}`} />{label}
        </label>
      {/each}
      {#if form.visit !== "any"}
        <div class="grid max-w-[10rem] gap-1">
          <label for="bc-days" class="text-[13px] text-muted-foreground">{w.filters.days}</label>
          <input id="bc-days" class={`${input} font-mono`} inputmode="numeric" autocomplete="off" bind:value={form.days} oninput={changed} data-testid="bc-days" />
          {#if errors.days}<p class="text-[13px] text-destructive-text">{errors.days}</p>{/if}
        </div>
      {/if}
    </fieldset>
    <div class="grid max-w-xs gap-1">
      <label for="bc-spend" class="text-[13px] font-medium">{w.filters.minSpend}</label>
      <input id="bc-spend" class={`${input} font-mono`} inputmode="numeric" autocomplete="off" bind:value={form.minSpend} oninput={changed} data-testid="bc-spend" />
      <p class="text-[13px] text-muted-foreground">{w.filters.minSpendHint}</p>
      {#if errors.minSpend}<p class="text-[13px] text-destructive-text">{errors.minSpend}</p>{/if}
    </div>
    <label class="flex items-center gap-2 text-[14px]">
      <input type="checkbox" bind:checked={form.kasbon} onchange={changed} data-testid="bc-kasbon" />{w.filters.kasbon}
    </label>
    <p class="rounded-lg bg-secondary px-3 py-2 text-[14px] font-medium" aria-live="polite" data-testid="broadcast-preview">
      {#if previewing && !preview}{w.previewLoading}{:else if preview}{previewText(preview)}{:else}{w.invalid}{/if}
    </p>
  {:else if step === "message"}
    <div class="grid gap-1.5">
      <label for="bc-name" class="text-[13px] font-medium">{w.name}</label>
      <input id="bc-name" class={input} maxlength={80} placeholder={w.namePlaceholder} bind:value={name} data-testid="bc-name" />
      {#if errors.name}<p class="text-[13px] text-destructive-text">{errors.name}</p>{/if}
    </div>
    <div class="grid gap-1.5">
      <label for="bc-body" class="text-[13px] font-medium">{w.body}</label>
      <textarea id="bc-body" rows="4" maxlength={1000} class={area} placeholder={w.bodyPlaceholder} bind:value={body} data-testid="bc-body"></textarea>
      <p class="text-[13px] text-muted-foreground">{w.bodyHint}</p>
      {#if errors.body}<p class="text-[13px] text-destructive-text">{errors.body}</p>{/if}
    </div>
    {#if body.trim() !== ""}
      <div class="grid gap-1 rounded-lg border border-border bg-card p-3" data-testid="bc-sample">
        <p class="text-[12px] text-muted-foreground">{w.sample}</p>
        <p class="whitespace-pre-wrap text-[14px]">{sampleMessage(body.trim(), session.business?.name ?? "")}</p>
      </div>
    {/if}
    <fieldset class="grid gap-2">
      <legend class="mb-1 text-[13px] font-medium">{w.mode}</legend>
      <label class="grid gap-0.5 text-[14px]">
        <span class="flex items-center gap-2"><input type="radio" name="mode" value="manual" bind:group={mode} data-testid="mode-manual" />{w.modeManual}</span>
        <span class="ps-6 text-[13px] text-muted-foreground">{w.modeManualHint}</span>
      </label>
      <label class="grid gap-0.5 text-[14px]">
        <span class="flex items-center gap-2"><input type="radio" name="mode" value="mock" disabled={!providerReady} bind:group={mode} data-testid="mode-mock" />{w.modeMock}</span>
        <span class="ps-6 text-[13px] text-muted-foreground">{providerReady ? w.modeMockHint : w.modeMockOff}</span>
      </label>
    </fieldset>
  {:else}
    <fieldset class="grid gap-2">
      <legend class="mb-1 text-[13px] font-medium">{w.when}</legend>
      <label class="flex items-center gap-2 text-[14px]"><input type="radio" name="when" value="now" bind:group={when} data-testid="when-now" />{w.now}</label>
      <label class="flex items-center gap-2 text-[14px]">
        <input type="radio" name="when" value="later" disabled={mode !== "mock"} bind:group={when} data-testid="when-later" />{w.later}
      </label>
      {#if when === "later"}
        <div class="grid max-w-xs gap-1">
          <label for="bc-at" class="text-[13px] text-muted-foreground">{w.at}</label>
          <input id="bc-at" type="datetime-local" class={input} bind:value={at} data-testid="bc-at" />
          {#if errors.at}<p class="text-[13px] text-destructive-text">{errors.at}</p>{/if}
        </div>
      {/if}
    </fieldset>
    <div class="grid gap-1 rounded-lg border border-border bg-card p-3" data-testid="bc-review">
      <p class="text-[12px] text-muted-foreground">{w.review}</p>
      <p class="text-[14px]">{fill(w.reviewLine, { name: name.trim(), count: preview?.eligible ?? 0, mode: mode === "manual" ? messages.broadcast.list.mode.manual : messages.broadcast.list.mode.mock })}</p>
    </div>
  {/if}

  <div class="flex flex-wrap justify-between gap-2">
    <div class="flex gap-2">
      <Button variant="outline" href="/admin/broadcast">{w.cancel}</Button>
      {#if step !== "segment"}
        <Button variant="outline" onclick={() => (step = step === "send" ? "message" : "segment")} data-testid="bc-back">{w.back}</Button>
      {/if}
    </div>
    {#if step === "send"}
      <Button disabled={busy || (preview?.eligible ?? 0) === 0} onclick={submit} data-testid="bc-submit">{busy ? messages.common.saving : when === "later" ? w.submitLater : w.submit}</Button>
    {:else}
      <Button onclick={next} data-testid="bc-next">{w.next}</Button>
    {/if}
  </div>
</div>
