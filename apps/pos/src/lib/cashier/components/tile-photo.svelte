<script lang="ts">
// Thumbnail of a product tile (PAR-01). Nothing is drawn until the picture is there, and nothing when it cannot be
// read (offline without a cached copy): the tile then looks as it did before photos existed.
import type { ImageLoader } from "../../api/images";

let { loader, fileId }: { loader: ImageLoader; fileId: string } = $props();
let url = $state<string | null>(null);

$effect(() => {
  const id = fileId;
  url = null;
  let live = true;
  void loader.thumbUrl(id).then((u) => {
    if (live) url = u;
  });
  return () => {
    live = false;
  };
});
</script>

{#if url}
  <img src={url} alt="" class="size-11 shrink-0 rounded-md object-cover" loading="lazy" decoding="async" data-testid="tile-photo" />
{/if}
