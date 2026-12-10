<script lang="ts">
import { Badge } from "../components/ui/badge/index.js";
import { Button } from "../components/ui/button/index.js";
import * as Dialog from "../components/ui/dialog/index.js";
import { Input } from "../components/ui/input/index.js";
import { formatIDR } from "../pos/format.js";
import { type GalleryLabels, uiMessages } from "../pos/messages.js";
import { digitsToAmount } from "../pos/numpad.js";
import Numpad from "../pos/numpad.svelte";

let { labels = uiMessages.gallery }: { labels?: GalleryLabels } = $props();
let cash = $state("");

const swatches = [
  ["bg-primary", "primary"],
  ["bg-primary-strong", "primary-strong"],
  ["bg-brand-soft border border-brand-soft-border", "brand-soft"],
  ["bg-success-soft border border-success-border", "success-soft"],
  ["bg-destructive-soft", "destructive-soft"],
  ["bg-info-soft border border-info-border", "info-soft"],
  ["bg-accent", "accent (hover)"],
  ["bg-sidebar", "sidebar"],
] as const;
</script>

<div class="grid gap-5" data-testid="gallery">
  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-colours">
    <h2 id="g-colours" class="mb-3 text-[15px] font-semibold">{labels.colours}</h2>
    <ul class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      {#each swatches as [cls, name] (name)}
        <li class="flex items-center gap-2 text-xs text-muted-foreground">
          <span class="size-8 rounded-md {cls}" data-token={name}></span>
          <span class="num">{name}</span>
        </li>
      {/each}
    </ul>
  </section>

  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-buttons">
    <h2 id="g-buttons" class="mb-3 text-[15px] font-semibold">{labels.buttons}</h2>
    <div class="flex flex-wrap gap-2">
      <Button>{labels.primary}</Button>
      <Button variant="secondary">{labels.secondary}</Button>
      <Button variant="outline">{labels.outline}</Button>
      <Button variant="ghost">{labels.ghost}</Button>
      <Button variant="destructive">{labels.danger}</Button>
    </div>
  </section>

  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-field">
    <h2 id="g-field" class="mb-3 text-[15px] font-semibold">{labels.field}</h2>
    <label class="grid max-w-sm gap-1.5 text-[13px] text-foreground-2">
      {labels.fieldLabel}
      <Input placeholder={labels.fieldPlaceholder} />
    </label>
  </section>

  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-badges">
    <h2 id="g-badges" class="mb-3 text-[15px] font-semibold">{labels.badges}</h2>
    <div class="flex flex-wrap gap-2">
      <Badge variant="secondary">{labels.statusNew}</Badge>
      <Badge variant="brand">{labels.statusCooking}</Badge>
      <Badge variant="success">{labels.statusReady}</Badge>
      <Badge variant="info">{labels.statusWaiting}</Badge>
    </div>
  </section>

  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-dialog">
    <h2 id="g-dialog" class="mb-3 text-[15px] font-semibold">{labels.dialog}</h2>
    <Dialog.Root>
      <Dialog.Trigger>
        {#snippet child({ props })}
          <Button variant="outline" {...props}>{labels.dialogOpen}</Button>
        {/snippet}
      </Dialog.Trigger>
      <Dialog.Content>
        <Dialog.Header>
          <Dialog.Title>{labels.dialogTitle}</Dialog.Title>
          <Dialog.Description>{labels.dialogBody}</Dialog.Description>
        </Dialog.Header>
        <Dialog.Footer>
          <Dialog.Close>
            {#snippet child({ props })}
              <Button {...props}>{labels.dialogConfirm}</Button>
            {/snippet}
          </Dialog.Close>
        </Dialog.Footer>
      </Dialog.Content>
    </Dialog.Root>
  </section>

  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-numbers">
    <h2 id="g-numbers" class="mb-3 text-[15px] font-semibold">{labels.numbers}</h2>
    <p class="num text-[22px] font-medium tracking-[-0.5px]">{formatIDR(1234567)}</p>
  </section>

  <section class="rounded-xl border border-border bg-card p-4" aria-labelledby="g-numpad">
    <h2 id="g-numpad" class="mb-3 text-[15px] font-semibold">{labels.numpad}</h2>
    <p class="mb-3 text-[13px] text-foreground-2">
      {labels.cashReceived}
      <span class="num text-[22px] font-medium" data-testid="cash">{formatIDR(digitsToAmount(cash))}</span>
    </p>
    <Numpad bind:value={cash} showSubmit={false} />
  </section>
</div>
