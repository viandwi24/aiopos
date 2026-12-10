<script lang="ts">
// The home banner (spec "Titik masuk"): "Selesaikan pengaturan toko" while the wizard is not_started or in_progress.
// "Tutup" saves status dismissed and the banner goes. Owner only. Shown once to existing businesses, never again
// after closing or finishing.
import { Button } from "@pos/ui/ui/button";
import SparkleIcon from "phosphor-svelte/lib/Sparkle";
import { messages } from "#lib";
import { makeApiClient } from "../../../api/client.js";
import { session } from "../../../api/session.svelte.js";
import { SetupApi } from "../api.js";

const m = messages.setupUi.banner;
const api = new SetupApi(makeApiClient(), () => session.businessId);

let status = $state<"hidden" | "not_started" | "in_progress">("hidden");
let version = 0;
let answers: Record<string, unknown> = {};
let loadedFor = "";

$effect(() => {
  const business = session.businessId;
  if (business === null || business === loadedFor || !session.can("settings.manage", "module.manage")) return;
  loadedFor = business;
  void api.get().then((r) => {
    if (!r.ok) return;
    version = r.data.version;
    answers = r.data.answers;
    status = r.data.status === "not_started" || r.data.status === "in_progress" ? r.data.status : "hidden";
  });
});

async function close() {
  // The saved answers are sent back unchanged; only the status changes.
  const r = await api.save({ version, answers, status: "dismissed" });
  status = "hidden";
  if (!r.ok && "conflict" in r) version = r.conflict.version;
}
</script>

{#if status !== "hidden"}
  <section class="flex flex-wrap items-center gap-3 rounded-lg border border-brand-soft-border bg-brand-soft px-3.5 py-3 text-brand-soft-text" aria-label={m.title} data-testid="setup-banner">
    <SparkleIcon class="size-5 shrink-0" aria-hidden="true" />
    <div class="grid min-w-0 flex-1 gap-0.5">
      <p class="text-[14px] font-medium">{m.title}</p>
      <p class="text-[13px]">{m.body}</p>
    </div>
    <div class="flex items-center gap-2">
      <Button href="/admin/atur-cepat?dari=banner" size="sm" class="min-h-11">{status === "in_progress" ? m.resume : m.start}</Button>
      <Button variant="ghost" size="sm" class="min-h-11" onclick={close}>{m.close}</Button>
    </div>
  </section>
{/if}
