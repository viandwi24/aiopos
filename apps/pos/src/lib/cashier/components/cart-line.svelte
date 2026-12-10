<script lang="ts">
// One line of the cart (DESIGN.md 3.12): name and line total on top; unit price, stepper, note and remove below.
// Next wave (extensions.ts): modifiers, line discount and void item plug in via `lineActions` / the line_actions slot.
import { formatIDR, QtyStepper } from "@pos/ui";
import { Slot } from "@pos/ui/modules";
import NotePencilIcon from "phosphor-svelte/lib/NotePencil";
import TagIcon from "phosphor-svelte/lib/Tag";
import TrashIcon from "phosphor-svelte/lib/Trash";
import type { Snippet } from "svelte";
import { fill, messages } from "#lib";
import { formatQty, lineGross, lineTotal, MAX_NOTE_LENGTH } from "../cart";
import { percentText } from "../discounts";
import { modifiersTotal, modifierText } from "../modifiers";
import type { CartLine } from "../types";

const m = messages.kasir.cart;

interface Props {
  line: CartLine;
  onstep: (lineId: string, deltaMilli: number) => void;
  onedit: (lineId: string) => void;
  onremove: (lineId: string) => void;
  onnote: (lineId: string, note: string) => void;
  /** Opens the line discount (CORE-12). Without it there is no discount button. */
  ondiscount?: (lineId: string) => void;
  /** What the line discount takes off, from the order totals (computeOrder). */
  lineDiscount?: number;
  /** Extension point: more controls under the line (see extensions.ts). */
  lineActions?: Snippet<[CartLine]>;
}

let { line, onstep, onedit, onremove, onnote, ondiscount, lineDiscount = 0, lineActions }: Props = $props();

const options = $derived(modifierText(line.modifiers));
const d = $derived(line.discount ?? null);
const dm = messages.kasir.discount;

let noteOpen = $state(false);
const showNote = $derived(noteOpen || line.note !== "");
const label = $derived(line.variant_name ? `${line.product_name} ${line.variant_name}` : line.product_name);
const iconButton =
  "grid size-[48px] shrink-0 place-items-center rounded-md text-foreground-2 hover:bg-accent hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";
</script>

<li class="grid gap-1.5 border-b border-border-2 py-2.5 last:border-b-0" data-testid="cart-line">
  <div class="flex items-start justify-between gap-3">
    <p class="min-w-0 text-[14px] leading-snug font-medium">
      {line.product_name}{#if line.variant_name}<span class="font-normal text-foreground-2"> · {line.variant_name}</span>{/if}
    </p>
    <p class="num shrink-0 text-end text-[14px] font-semibold" data-testid="line-total">
      {#if d}<span class="me-1 text-[12px] font-normal text-muted-foreground line-through">{formatIDR(lineGross(line))}</span>{/if}{formatIDR(lineTotal(line))}
    </p>
  </div>
  {#if options}
    <p class="text-[12px] leading-snug text-foreground-2" data-testid="line-options">{fill(m.optionsOf, { options })}</p>
  {/if}
  {#if d}
    <p class="flex items-baseline justify-between gap-2 text-[12px] text-success-text" data-testid="line-discount">
      <span>
        {fill(dm.shown, { value: d.kind === "percent" ? `${percentText(d.value)}%` : formatIDR(d.value) })}{#if d.approver_name} · {fill(dm.approvedBy, { name: d.approver_name })}{/if}{#if d.reason} · {d.reason}{/if}
      </span>
      <span class="num">−{formatIDR(lineDiscount)}</span>
    </p>
  {/if}

  <div class="flex items-center gap-1">
    <p class="num me-auto text-[12px] text-foreground-2">{fill(m.unitPrice, { price: formatIDR(line.unit_price + modifiersTotal(line.modifiers)) })}</p>
    {#if !showNote}
      <button type="button" class={iconButton} aria-label={fill(m.note, { name: label })} title={m.addNote} onclick={() => (noteOpen = true)}>
        <NotePencilIcon aria-hidden="true" class="size-5" />
      </button>
    {/if}
    {#if ondiscount}
      <button type="button" class={iconButton} aria-label={fill(dm.lineLabel, { name: label })} title={dm.line} data-testid="line-discount-open" onclick={() => ondiscount(line.id)}>
        <TagIcon aria-hidden="true" class="size-5" />
      </button>
    {/if}
    <button type="button" class={iconButton} aria-label={fill(m.remove, { name: label })} onclick={() => onremove(line.id)}>
      <TrashIcon aria-hidden="true" class="size-5" />
    </button>
    <QtyStepper
      value={formatQty(line.qty_milli)}
      valueTestId="line-qty"
      labels={{
        less: fill(m.less, { name: label }),
        more: fill(m.more, { name: label }),
        edit: fill(m.editQty, { name: label }),
      }}
      onless={() => onstep(line.id, -1000)}
      onmore={() => onstep(line.id, 1000)}
      onedit={() => onedit(line.id)}
    />
  </div>

  {#if showNote}
    <input
      type="text"
      class="h-[44px] w-full rounded-md border border-input bg-muted px-3 text-[14px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
      aria-label={fill(m.note, { name: label })}
      placeholder={m.notePlaceholder}
      maxlength={MAX_NOTE_LENGTH}
      data-no-scan
      value={line.note}
      oninput={(e) => onnote(line.id, e.currentTarget.value)}
    />
  {/if}

  {@render lineActions?.(line)}
  <Slot name="cashier.line_actions" props={{ line }} />
</li>
