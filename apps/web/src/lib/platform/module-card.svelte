<script lang="ts">
// One module as a card: icon, name, one line, state, and the switch. Active cards get a green tint; orange stays
// for the primary action only (DESIGN.md).
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { messages } from "#lib";
import { ICON_COMPONENTS } from "./module-icon-components.js";
import { moduleHref, moduleIconName } from "./module-icons.js";

interface Props {
  moduleKey: string;
  name: string;
  about: string;
  status: "active" | "trial" | "disabled";
  example?: boolean;
  /** "Setelah itu Rp…" and "Uji coba sampai …", shown small under the description. */
  notes?: string[];
  buttonLabel: string;
  busy?: boolean;
  disabled?: boolean;
  error?: string | null;
  onToggle: () => void;
}

let {
  moduleKey,
  name,
  about,
  status,
  example = false,
  notes = [],
  buttonLabel,
  busy = false,
  disabled = false,
  error = null,
  onToggle,
}: Props = $props();

const m = messages.platform.modules;
const Icon = $derived(ICON_COMPONENTS[moduleIconName(moduleKey)]);
const on = $derived(status !== "disabled");
const href = $derived(on ? moduleHref(moduleKey) : null);
</script>

<li
  class="flex flex-col gap-3 rounded-2xl border bg-card p-5 shadow-sm transition-shadow hover:shadow-md {on ? 'border-success-border bg-success-soft/40' : 'border-border'}"
  data-testid="module-row"
  data-key={moduleKey}
  data-on={on}
>
  <div class="flex items-center gap-3">
    <span class="grid size-12 shrink-0 place-items-center rounded-xl {on ? 'bg-success-soft text-success-text' : 'bg-brand-soft text-brand-soft-text'}" aria-hidden="true">
      <Icon class="size-7" weight="duotone" />
    </span>
    <div class="grid min-w-0 flex-1 gap-0.5">
      <p class="font-medium leading-snug">
        {name}
        {#if example}<Badge variant="outline" class="ms-1.5 align-middle">{m.example}</Badge>{/if}
      </p>
      <Badge variant={on ? "success" : "secondary"} class="w-fit" data-testid="module-state">{on ? (status === "trial" ? m.trial : m.on) : m.off}</Badge>
    </div>
  </div>
  {#if about}<p class="text-sm text-foreground-2">{about}</p>{/if}
  {#each notes as note (note)}<p class="text-xs text-muted-foreground">{note}</p>{/each}
  <div class="mt-auto flex flex-wrap items-center gap-2 pt-1">
    <Button variant={on ? "outline" : "default"} {disabled} onclick={onToggle}>{buttonLabel}</Button>
    {#if href}<a {href} class="text-sm font-medium text-primary-strong hover:text-primary-hover">{m.open}</a>{/if}
  </div>
  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}
</li>
