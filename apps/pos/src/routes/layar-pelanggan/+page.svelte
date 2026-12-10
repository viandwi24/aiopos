<script lang="ts">
// Customer display (PKG-02): fullscreen, no PIN, no sale. It listens to `GET /v1/stream` and shows the state the
// cashier of the outlet publishes (`display.state`); when it starts it says hello so the cashier publishes again.
// Docs: docs/specs/device-roles.md. The transport choice (server relay, not BroadcastChannel) is written there.

import { onMount } from "svelte";
import { peran } from "#lib/messages/peran.js";
import { goto } from "$app/navigation";
import { API_BASE_URL } from "../../lib/api/base-url";
import { makeDisplayApi } from "../../lib/api/display";
import { DeviceStream, type StreamState } from "../../lib/api/stream";
import { bootRole } from "../../lib/roles/boot";
import CustomerDisplay from "../../lib/roles/customer-display.svelte";
import { readFrom, readState, received, START, tick, type View } from "../../lib/roles/display-state";

let view = $state.raw<View>(START);
let live = $state<StreamState>("connecting");
let ready = $state(false);

onMount(() => {
  let stream: DeviceStream | null = null;
  let timer: ReturnType<typeof setInterval> | undefined;
  let gone = false;
  void bootRole("customer_display").then((boot) => {
    if (gone) return;
    if (!boot.ok) {
      void goto(boot.to, { replaceState: true });
      return;
    }
    ready = true;
    const api = makeDisplayApi({ baseUrl: API_BASE_URL, readToken: boot.token });
    stream = new DeviceStream({
      baseUrl: API_BASE_URL,
      readToken: boot.token,
      onEvent: (e) => {
        if (e.event === "display.state") {
          const next = readState(e.data);
          if (next) view = received(view, next, Date.now(), readFrom(e.data));
        } else if (e.event === "ready") {
          void api.hello(); // a cashier publishes again, so the screen is never blank on a busy till
        }
      },
      onState: (s) => {
        live = s;
      },
    });
    stream.start();
    timer = setInterval(() => (view = tick(view, Date.now())), 1000);
  });
  return () => {
    gone = true;
    stream?.stop();
    if (timer) clearInterval(timer);
  };
});
</script>

<svelte:head>
  <title>{peran.display.title}</title>
</svelte:head>

{#if ready}
  <CustomerDisplay state={view.state} offline={live === "off"} />
{/if}
