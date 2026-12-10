<script lang="ts">
// Excel and CSV of what is on screen; the server writes the file, the page only saves it.
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { saveBlob } from "../accounting/api.js";
import { fill } from "../catalog/text.js";
import type { ExportFormat, ReconcileApi, ReconFilter } from "./reconcile-api.js";
import { problemTextOf } from "./reconcile-rules.js";

let {
  api,
  report,
  filter,
  disabled = false,
}: {
  api: ReconcileApi;
  report: "reconciliation" | "settlement";
  filter: ReconFilter;
  disabled?: boolean;
} = $props();

const m = messages.reconcile.match;
let busy = $state<ExportFormat | null>(null);

async function download(format: ExportFormat) {
  if (busy) return;
  busy = format;
  const a = await api.export(report, format, filter);
  busy = null;
  if (!a.ok) {
    toast.error(fill(m.exportFailed, { reason: problemTextOf(a.problem) }));
    return;
  }
  saveBlob(a.data.blob, a.data.filename ?? `${report}.${format}`);
}
</script>

<div class="flex gap-2">
  <Button size="sm" variant="outline" disabled={disabled || busy !== null} onclick={() => void download("xlsx")} data-testid={`recon-export-xlsx-${report}`}>{m.exportXlsx}</Button>
  <Button size="sm" variant="outline" disabled={disabled || busy !== null} onclick={() => void download("csv")} data-testid={`recon-export-csv-${report}`}>{m.exportCsv}</Button>
</div>
