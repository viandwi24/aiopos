<script lang="ts">
// Queue screen (PKG-02): "Sedang disiapkan" and "Siap diambil" in big type. Fullscreen, no PIN, reads only
// `GET /v1/queue`. It polls every 15 seconds and at once on a `change` signal; a failed poll keeps the last board
// and says so. Which orders are on it is the server's rule (kitchen ticket status, else the cashier's "Panggil").

import { onMount } from "svelte";
import { peran } from "#lib/messages/peran.js";
import { goto } from "$app/navigation";
import { API_BASE_URL } from "../../lib/api/base-url";
import { makeDisplayApi } from "../../lib/api/display";
import { DeviceStream } from "../../lib/api/stream";
import { bootRole } from "../../lib/roles/boot";
import { afterPoll, QUEUE_POLL_MS, QUEUE_START, type QueueView } from "../../lib/roles/queue";
import QueueBoardView from "../../lib/roles/queue-board.svelte";

let view = $state.raw<QueueView>(QUEUE_START);
let ready = $state(false);

onMount(() => {
  let stream: DeviceStream | null = null;
  let timer: ReturnType<typeof setInterval> | undefined;
  let gone = false;
  void bootRole("queue_display").then((boot) => {
    if (gone) return;
    if (!boot.ok) {
      void goto(boot.to, { replaceState: true });
      return;
    }
    ready = true;
    const api = makeDisplayApi({ baseUrl: API_BASE_URL, readToken: boot.token });
    let polling = false;
    const poll = async (): Promise<void> => {
      if (polling) return;
      polling = true;
      try {
        view = afterPoll(view, await api.queue(), Date.now());
      } finally {
        polling = false;
      }
    };
    void poll();
    timer = setInterval(() => void poll(), QUEUE_POLL_MS);
    stream = new DeviceStream({
      baseUrl: API_BASE_URL,
      readToken: boot.token,
      onEvent: (e) => {
        if (e.event === "change" || e.event === "ready") void poll();
      },
    });
    stream.start();
  });
  return () => {
    gone = true;
    stream?.stop();
    if (timer) clearInterval(timer);
  };
});
</script>

<svelte:head>
  <title>{peran.queue.title}</title>
</svelte:head>

{#if ready}
  <QueueBoardView {view} />
{/if}
