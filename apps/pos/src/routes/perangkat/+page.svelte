<script lang="ts">
import { Button } from "@pos/ui/ui/button";
import { onMount } from "svelte";
import { fill, messages } from "#lib";
import { qrisSoundOn, setQrisSound } from "../../lib/cashier/qris-sound";
import { openCashierStore } from "../../lib/cashier/store";
import type { DeviceIdentity } from "../../lib/cashier/types";
import { currentInstallEnv } from "../../lib/device/install";
import { persistence } from "../../lib/device/persist.svelte";
import { readIdentity } from "../../lib/device/storage";

const m = messages.perangkat.info;

let identity = $state<DeviceIdentity | null>(null);
let homeScreen = $state(false);
let qrisSound = $state(true);

onMount(() => {
  // The Android wrapper (Capacitor) does not report "standalone", but it is an installed app all the same.
  const env = currentInstallEnv();
  homeScreen = env.standalone || env.native;
  qrisSound = qrisSoundOn();
  openCashierStore().then(
    async (store) => {
      identity = (await readIdentity(store)) ?? null;
    },
    () => {
      // The device line says "not paired"; the storage lines do not need the database.
    },
  );
});
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="mx-auto grid max-w-md gap-5 p-6" data-testid="device-info">
  <h1 class="text-[22px] font-semibold">{m.title}</h1>
  <dl class="grid gap-4">
    <div class="grid gap-1" data-testid="info-storage" data-state={persistence.state}>
      <dt class="text-[13px] text-foreground-2">{m.storage.label}</dt>
      <dd class="text-[15px]">{m.storage[persistence.state]}</dd>
    </div>
    <div class="grid gap-1" data-testid="info-opened">
      <dt class="text-[13px] text-foreground-2">{m.opened.label}</dt>
      <dd class="text-[15px]">{homeScreen ? m.opened.homeScreen : m.opened.browser}</dd>
    </div>
    <div class="grid gap-1" data-testid="info-device">
      <dt class="text-[13px] text-foreground-2">{m.device.label}</dt>
      <dd class="text-[15px]">
        {identity
          ? fill(m.device.paired, { outlet: identity.outlet_code, device: identity.device_code })
          : m.device.unpaired}
      </dd>
    </div>
  </dl>
  <label class="flex items-start gap-3 rounded-lg border border-border p-3" data-testid="qris-sound-setting">
    <input
      type="checkbox"
      class="mt-1 size-5"
      checked={qrisSound}
      onchange={(e) => {
        qrisSound = e.currentTarget.checked;
        setQrisSound(qrisSound);
      }}
    />
    <span class="grid gap-0.5">
      <span class="text-[15px] font-medium">{m.qrisSound.label}</span>
      <span class="text-[13px] text-foreground-2">{m.qrisSound.hint}</span>
    </span>
  </label>
  <div class="flex flex-wrap gap-2">
    <Button href="/kasir">{messages.kasir.title}</Button>
  </div>
</main>
