<script lang="ts">
// The answer of a refused call on an attendance page: module off, no permission, or another problem.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import { attendanceProblemText } from "./api.js";

let { problem }: { problem: ApiProblem } = $props();
const m = messages.attendance;
</script>

{#if problem.code === "module_not_active"}
  <Alert data-testid="attendance-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
{:else if problem.status === 403}
  <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
{:else}
  <Alert variant="destructive" role="alert"><AlertDescription>{attendanceProblemText(problem)}</AlertDescription></Alert>
{/if}
