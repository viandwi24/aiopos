<script lang="ts">
// Receive numbers for one serialized variant: type or paste them (one per line), or scan with the camera, choose the
// outlet and send. Numbers that are wrong or already known come back one by one; the rest are taken.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import Select from "../ui/select.svelte";
import { type ImeiApi, type ImeiVariant, imeiProblemText } from "./api.js";
import { appendSerial, parseSerials } from "./pure.js";
import { type ScanError, scanSupported, startScan } from "./scanner.js";

let {
  open = $bindable(),
  variant,
  outlets,
  api,
  ondone,
}: {
  open: boolean;
  variant: ImeiVariant | null;
  outlets: { id: string; name: string }[];
  api: ImeiApi;
  ondone: () => void;
} = $props();
const m = messages.imei.receive;

let text = $state("");
let reference = $state("");
let outletId = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let rejected = $state<{ serial: string; code: string }[]>([]);
let scanning = $state(false);
let video = $state<HTMLVideoElement | null>(null);
let cameraProblem = $state<ScanError | null>(null);

const numbers = $derived(parseSerials(text));

$effect(() => {
  if (open) {
    if (outletId === "" && outlets.length > 0) outletId = outlets[0]?.id ?? "";
    return;
  }
  text = "";
  reference = "";
  error = null;
  rejected = [];
  scanning = false;
});

$effect(() => {
  if (!scanning) {
    cameraProblem = null;
    return;
  }
  if (!video) return;
  if (!scanSupported()) {
    cameraProblem = "unsupported";
    return;
  }
  let handle: { stop(): void } | null = null;
  let gone = false;
  startScan(video, (code) => {
    text = appendSerial(text, code);
  }).then(
    (h) => {
      if (gone) h.stop();
      else handle = h;
    },
    (e: ScanError) => {
      cameraProblem = e;
    },
  );
  return () => {
    gone = true;
    handle?.stop();
  };
});

async function submit() {
  if (!variant || numbers.length === 0 || outletId === "") {
    error = m.invalid;
    return;
  }
  busy = true;
  error = null;
  const result = await api.receive({
    variant_id: variant.variant_id,
    outlet_id: outletId,
    ...(reference.trim() ? { reference: reference.trim() } : {}),
    items: numbers.map((serial) => ({ id: uuidv7(), serial })),
  });
  busy = false;
  if (!result.ok) {
    error = imeiProblemText(result.problem);
    return;
  }
  rejected = result.data.rejected;
  if (result.data.created > 0) toast.success(fill(m.done, { n: result.data.created }));
  // Keep only what was refused, so the owner can fix those and send again.
  const bad = new Set(rejected.map((r) => r.serial));
  text = numbers.filter((n) => bad.has(n)).join("\n");
  ondone();
  if (rejected.length === 0) {
    scanning = false;
    open = false;
  }
}
</script>

<Dialog.Root bind:open onOpenChange={(o) => { if (!o) scanning = false; }}>
  <Dialog.Content>
    {#if variant}
      <Dialog.Header>
        <Dialog.Title>{fill(m.title, { name: variant.variant_name ? `${variant.product_name} · ${variant.variant_name}` : variant.product_name })}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      <div class="grid gap-3">
        <Select label={m.outlet} bind:value={outletId} data-testid="imei-outlet">
          {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
        <label class="grid gap-1.5 text-[13px] font-medium">
          {m.reference}
          <Input placeholder={m.referencePlaceholder} bind:value={reference} maxlength={120} />
        </label>
        <label class="grid gap-1.5 text-[13px] font-medium">
          {m.numbers} <span class="font-normal text-muted-foreground">({fill(m.count, { n: numbers.length })})</span>
          <textarea
            class="min-h-[140px] rounded-md border border-input bg-background px-3 py-2 font-mono text-[14px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
            bind:value={text}
            data-testid="imei-numbers"
          ></textarea>
        </label>
        <Button variant="outline" onclick={() => (scanning = !scanning)}>{scanning ? m.scanClose : m.scan}</Button>
        {#if scanning}
          {#if cameraProblem}
            <Alert variant="warning" role="alert"><AlertDescription>{cameraProblem === "denied" ? m.cameraDenied : m.cameraUnsupported}</AlertDescription></Alert>
          {:else}
            <!-- svelte-ignore a11y_media_has_caption -->
            <video bind:this={video} class="aspect-video w-full rounded-lg bg-secondary" playsinline muted></video>
          {/if}
        {/if}
        {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
        {#if rejected.length > 0}
          <Alert variant="warning" role="alert" data-testid="imei-rejected">
            <AlertDescription>
              {m.rejected}
              {#each rejected as r, i (r.serial)}{i > 0 ? "; " : " "}<span class="num">{r.serial}</span> ({m.codes[r.code as keyof typeof m.codes] ?? r.code}){/each}
            </AlertDescription>
          </Alert>
        {/if}
      </div>
      <Dialog.Footer>
        <Button onclick={submit} disabled={busy || numbers.length === 0} data-testid="imei-submit">{m.submit}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
