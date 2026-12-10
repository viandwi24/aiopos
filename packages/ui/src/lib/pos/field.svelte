<script lang="ts">
// Label + input + hint or error in one block. Wraps the edmi Input so the label is always tied to it
// and an error is read out (aria-invalid, aria-describedby). Not an edmi component: it adds behaviour.
import type { HTMLInputAttributes } from "svelte/elements";
import { Input } from "../components/ui/input/index.js";
import { cn } from "../utils.js";
import { uiMessages } from "./messages.js";

type Props = Omit<HTMLInputAttributes, "type" | "id" | "size" | "files"> & {
  label: string;
  /** Help under the input. Hidden while an error shows. */
  hint?: string;
  error?: string;
  type?: Exclude<NonNullable<HTMLInputAttributes["type"]>, "file">;
  /** The 48 px cashier height instead of 36 px. */
  touch?: boolean;
  requiredLabel?: string;
  value?: string | number | null;
};

let {
  label,
  hint,
  error,
  touch = false,
  requiredLabel = uiMessages.field.required,
  value = $bindable(),
  class: className,
  required,
  ...rest
}: Props = $props();

const uid = $props.id();
const inputId = `${uid}-input`;
const noteId = `${uid}-note`;
const note = $derived(error ?? hint);
</script>

<div class={cn("grid gap-1.5", className)} data-slot="field">
  <label for={inputId} class="text-[13px] font-medium text-foreground">
    {label}
    {#if required}<span class="font-normal text-muted-foreground">({requiredLabel})</span>{/if}
  </label>
  <Input
    {...rest}
    id={inputId}
    bind:value
    {required}
    aria-invalid={error ? true : undefined}
    aria-describedby={note ? noteId : undefined}
    class={cn(touch && "h-[48px] text-[15px]", error && "border-destructive")}
  />
  {#if note}
    <p id={noteId} class={cn("text-xs", error ? "text-destructive-text" : "text-muted-foreground")} role={error ? "alert" : undefined}>
      {note}
    </p>
  {/if}
</div>
