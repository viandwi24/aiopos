<script lang="ts">
// Excel and CSV of the report on screen; the server writes the file, the page only saves it.
import { Button } from "@pos/ui/ui/button";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import {
  type AccountingApi,
  accountingProblemText,
  type ExportFormat,
  type ExportReport,
  saveBlob,
} from "./api.js";

let {
  api,
  report,
  query,
  disabled = false,
}: {
  api: AccountingApi;
  report: ExportReport;
  query: { from?: string; to?: string; as_of?: string; account_id?: string };
  disabled?: boolean;
} = $props();

const m = messages.accounting.export;
let busy = $state<ExportFormat | null>(null);

async function download(format: ExportFormat) {
  if (busy) return;
  busy = format;
  const a = await api.export({ report, format, ...query });
  busy = null;
  if (!a.ok) {
    toast.error(fill(m.failed, { reason: accountingProblemText(a.problem) }));
    return;
  }
  saveBlob(a.data.blob, a.data.filename ?? `akuntansi-${report}.${format}`);
}
</script>

<div class="flex gap-2">
  {#each ["xlsx", "csv"] as const as format (format)}
    <Button size="sm" variant="outline" disabled={disabled || busy !== null} onclick={() => void download(format)} data-testid={`accounting-export-${format}`}>
      {m[format]}
    </Button>
  {/each}
</div>
