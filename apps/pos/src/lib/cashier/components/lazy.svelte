<script lang="ts" generics="C extends Component<any>">
// Loads a rarely used dialog when `when` first turns true or a few seconds after the screen rendered, then keeps it mounted (so closing still animates and
// its state survives). Keeps the first load of the cashier small: a closed dialog costs no download.
// `props` is passed through as given; use get/set pairs for values the dialog binds (open).
import type { Component, ComponentProps } from "svelte";
import { onMount } from "svelte";
import { messages } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { createLazyLoader } from "./lazy-loader";

type Props = {
  load: () => Promise<{ default: C }>;
  when: boolean;
  props: ComponentProps<C>;
};
const { load, when, props }: Props = $props();
let Loaded = $state.raw<C | null>(null);
// A failed download (offline before the precache finished, a chunk that is gone) must not leave a dead tap: it says so
// and the next tap, or the network coming back, tries again.
let failed = $state(false);

const loader = createLazyLoader(
  () => load(),
  (m) => {
    failed = false;
    Loaded = m.default;
  },
  (wanted) => {
    failed = true;
    if (wanted) toast.error(messages.lazy.failed);
  },
);

function start(): void {
  loader.start(when);
}

$effect(() => {
  if (when) start();
});

$effect(() => {
  if (!failed) return;
  const retry = () => start();
  window.addEventListener("pointerdown", retry, { capture: true });
  window.addEventListener("online", retry);
  return () => {
    window.removeEventListener("pointerdown", retry, { capture: true });
    window.removeEventListener("online", retry);
  };
});

// Fetch the chunk a few seconds after the screen rendered, once the browser is idle, so a first tap rarely waits for a
// download and a device that goes offline early still has it (the service worker may not have finished its precache).
// The wait keeps the prefetch out of the initial load, which e2e/shell.spec.ts budgets.
const PREFETCH_DELAY_MS = 3000;
onMount(() => {
  let idle: number | undefined;
  const timer = setTimeout(() => {
    if (typeof requestIdleCallback === "function") idle = requestIdleCallback(start, { timeout: 2000 });
    else start();
  }, PREFETCH_DELAY_MS);
  return () => {
    clearTimeout(timer);
    if (idle !== undefined && typeof cancelIdleCallback === "function") cancelIdleCallback(idle);
  };
});
</script>

{#if Loaded}
  <Loaded {...props} />
{/if}
