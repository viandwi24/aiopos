<script lang="ts">
// Full screens that modules open over the sale screen (today: the kitchen screen). Mounted once by the cashier page;
// it renders nothing while no module screen is open, and loads a module's screen only when it is asked for.
import type { Component } from "svelte";
import { getModuleHost } from "../cashier/module-host.svelte";
import { ATTENDANCE_KEY } from "./attendance/rows.js";
import { registry } from "./index.js";
import { KITCHEN_KEY } from "./kitchen/rows.js";
import { closeModuleScreen, moduleScreen } from "./screen-state.svelte.js";

type ScreenProps = { host: NonNullable<ReturnType<typeof getModuleHost>>; onclose: () => void };
const host = $derived(getModuleHost());
let kitchen = $state.raw<Component<ScreenProps> | null>(null);
let attendance = $state.raw<Component<ScreenProps> | null>(null);

$effect(() => {
  if (moduleScreen.id === KITCHEN_KEY && registry.isActive(KITCHEN_KEY) && !kitchen) {
    void import("./kitchen/screen.svelte").then((m) => {
      kitchen = m.default as Component<ScreenProps>;
    });
  }
});

$effect(() => {
  if (moduleScreen.id === ATTENDANCE_KEY && registry.isActive(ATTENDANCE_KEY) && !attendance) {
    void import("./attendance/screen.svelte").then((m) => {
      attendance = m.default as Component<ScreenProps>;
    });
  }
});

// A module switched off while its screen is open takes the screen with it.
$effect(() => {
  if (moduleScreen.id === KITCHEN_KEY && !registry.isActive(KITCHEN_KEY)) closeModuleScreen();
  if (moduleScreen.id === ATTENDANCE_KEY && !registry.isActive(ATTENDANCE_KEY)) closeModuleScreen();
});
</script>

{#if host && moduleScreen.id === KITCHEN_KEY && kitchen}
  {@const Screen = kitchen}
  <Screen {host} onclose={closeModuleScreen} />
{:else if host && moduleScreen.id === ATTENDANCE_KEY && attendance}
  {@const Screen = attendance}
  <Screen {host} onclose={closeModuleScreen} />
{/if}
