<script lang="ts">
// "Profil toko" in the Usaha tab (PAR-19): phone and address of an outlet, the header of its receipt. Saved on its own
// button (PATCH /outlets/{id}), not with the settings save bar, because it is another resource. Coordinates for the
// attendance radius live in the attendance module (PAR-14), not here.
import { Field } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";
import type { Outlet, SettingsApi } from "./api.js";
import { settingsProblemText } from "./errors.js";

let { api, outlets, onsaved }: { api: SettingsApi; outlets: Outlet[] | null; onsaved: (o: Outlet) => void } =
  $props();
const m = messages.settings.profile;
const v = messages.settings.validation;

let outletId = $state("");
let phone = $state("");
let address = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let errors = $state<{ phone?: string; address?: string }>({});

const current = $derived(outlets?.find((o) => o.id === outletId) ?? null);
$effect(() => {
  if (outlets && outlets.length > 0 && !outlets.some((o) => o.id === outletId)) outletId = outlets[0].id;
});
$effect(() => {
  phone = current?.phone ?? "";
  address = current?.address ?? "";
  errors = {};
  error = null;
});
const dirty = $derived(
  current !== null && (phone.trim() !== (current.phone ?? "") || address.trim() !== (current.address ?? "")),
);

async function save(event: SubmitEvent) {
  event.preventDefault();
  if (!current || busy) return;
  errors = {
    ...([...phone.trim()].length > 30 ? { phone: v.phone } : {}),
    ...([...address.trim()].length > 300 ? { address: v.address } : {}),
  };
  if (Object.keys(errors).length > 0) return;
  busy = true;
  error = null;
  const result = await api.updateOutlet(current.id, { phone: phone.trim(), address: address.trim() });
  busy = false;
  if (!result.ok) {
    error = settingsProblemText(result.problem);
    return;
  }
  onsaved(result.data);
  toast.success(m.saved);
}
</script>

<Panel title={m.title} description={m.lead}>
  {#if outlets === null}
    <Skeleton class="h-24 w-full" />
  {:else if current}
    <form class="grid gap-3" onsubmit={save} novalidate data-testid="outlet-profile">
      {#if outlets.length > 1}
        <Select label={m.outlet} bind:value={outletId}>
          {#each outlets as o (o.id)}<option value={o.id}>{o.code} · {o.name}</option>{/each}
        </Select>
      {/if}
      <Field label={m.phone} type="tel" autocomplete="tel" error={errors.phone} bind:value={phone} />
      <Field label={m.address} autocomplete="street-address" error={errors.address} bind:value={address} />
      <p class="text-[13px] text-muted-foreground">{m.coordinates}</p>
      {#if error}<p class="text-[14px] text-destructive-text" role="alert">{error}</p>{/if}
      <div><Button type="submit" disabled={busy || !dirty} data-testid="save-outlet-profile">{busy ? m.saving : m.save}</Button></div>
    </form>
  {/if}
</Panel>
