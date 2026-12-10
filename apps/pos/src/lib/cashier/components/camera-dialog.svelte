<script lang="ts">
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import { messages } from "#lib";
import { type CameraErrorKind, type CameraHandle, cameraSupported, startCamera } from "../camera";

const m = messages.kasir.scan;

interface Props {
  open: boolean;
  oncode: (code: string) => void;
}

let { open = $bindable(), oncode }: Props = $props();

let video = $state<HTMLVideoElement | null>(null);
let problem = $state<CameraErrorKind | null>(null);

// The camera runs only while the dialog is open and is always released afterwards.
$effect(() => {
  if (!open) {
    problem = null; // a refusal must not outlive the dialog: the next opening asks again
    return;
  }
  if (!video) return;
  problem = cameraSupported() ? null : "unsupported";
  if (problem) return;
  let handle: CameraHandle | null = null;
  let gone = false;
  startCamera(video, (code) => {
    oncode(code);
    open = false; // one product per scan; the cashier reopens for the next
  }).then(
    (h) => {
      if (gone) h.stop();
      else handle = h;
    },
    (e: CameraErrorKind) => {
      problem = e;
    },
  );
  return () => {
    gone = true;
    handle?.stop();
  };
});

const problemText = $derived(problem === "denied" ? m.cameraDenied : m.cameraUnsupported);
</script>

<Dialog.Root bind:open>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{m.cameraTitle}</Dialog.Title>
      <Dialog.Description>{m.cameraBody}</Dialog.Description>
    </Dialog.Header>
    {#if problem}
      <Alert variant="warning" role="alert"><AlertDescription>{problemText}</AlertDescription></Alert>
    {:else}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video bind:this={video} class="aspect-video w-full rounded-lg bg-secondary" playsinline muted></video>
    {/if}
    <Dialog.Footer>
      <Button variant="outline" class="h-[48px]" onclick={() => (open = false)}>{m.cameraClose}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
