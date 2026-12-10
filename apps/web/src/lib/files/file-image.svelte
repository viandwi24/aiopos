<script lang="ts">
// A stored picture (photo or logo) read through the API: shows nothing, not a broken icon, while it loads or when it
// cannot be read. Without a file id it shows the `fallback` snippet, so a product without a photo looks as before.
import type { Snippet } from "svelte";
import type { FilesApi } from "./api.js";

type Props = {
  api: FilesApi;
  fileId: string | null | undefined;
  alt: string;
  thumb?: boolean;
  class?: string;
  fallback?: Snippet;
};

let { api, fileId, alt, thumb = true, class: className = "", fallback }: Props = $props();

let url = $state<string | null>(null);

$effect(() => {
  const id = fileId;
  url = null;
  if (!id) return;
  let live = true;
  void api.imageUrl(id, thumb).then((u) => {
    if (live) url = u;
  });
  return () => {
    live = false;
  };
});
</script>

{#if url}
  <img src={url} {alt} class={className} loading="lazy" decoding="async" />
{:else if fallback}
  {@render fallback()}
{/if}
