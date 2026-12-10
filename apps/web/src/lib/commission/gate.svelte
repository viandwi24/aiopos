<script lang="ts">
// The answer of a refused call on a commission page: module off, no permission, or another problem.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import { commissionProblemText } from "./api.js";

let { problem }: { problem: ApiProblem } = $props();
const m = messages.commission;
</script>

{#if problem.code === "module_not_active"}
  <Alert data-testid="commission-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
{:else if problem.status === 403}
  <Alert variant="destructive" role="alert"><AlertDescription>{m.errors.forbidden}</AlertDescription></Alert>
{:else}
  <Alert variant="destructive" role="alert"><AlertDescription>{commissionProblemText(problem)}</AlertDescription></Alert>
{/if}
