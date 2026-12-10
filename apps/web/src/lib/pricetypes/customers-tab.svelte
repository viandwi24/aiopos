<script lang="ts">
// Pelanggan: bulk type assignment by file, and one customer at a time from a searchable list.
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { CustomersApi } from "../customers/api.js";
import Select from "../ui/select.svelte";
import { type PriceType, type PriceTypesApi, priceTypesProblemText } from "./api.js";
import ImportBox from "./import-box.svelte";

let {
  api,
  canManage,
  onproblem,
}: { api: PriceTypesApi; canManage: boolean; onproblem: (p: unknown) => void } = $props();
const s = messages.pricetypes.customers;
const customersApi = new CustomersApi(makeApiClient(), () => session.businessId);

let types = $state<PriceType[]>([]);
let customers = $state<{ id: string; name: string; phone: string | null }[]>([]);
let typeOf = $state<Record<string, string>>({});
let query = $state("");

onMount(() => void load());

async function load() {
  const t = await api.types();
  if (!t.ok) {
    onproblem(t.problem);
    return;
  }
  types = t.data.items;
  const c = await customersApi.list({ query: query.trim() || undefined } as never, null, 50);
  if (!c.ok) {
    onproblem(c.problem);
    return;
  }
  customers = c.data.items.map((x) => ({ id: x.id, name: x.name, phone: x.phone ?? null }));
  const ids = customers.map((x) => x.id);
  const own = ids.length > 0 ? await api.customerTypes(ids) : null;
  typeOf = own?.ok
    ? Object.fromEntries(
        own.data.items.filter((i) => i.type_id).map((i) => [i.customer_id, i.type_id as string]),
      )
    : {};
}

async function change(id: string, value: string) {
  const result = await api.setCustomerType(id, value === "" ? null : value);
  if (!result.ok) {
    toast.error(priceTypesProblemText(result.problem));
    return;
  }
  typeOf = { ...typeOf, [id]: value };
  toast.success(s.saved);
}
</script>

<div class="grid gap-[14px]" data-testid="pricetypes-customers">
  <p class="max-w-xl text-[14px] text-foreground-2">{s.lead}</p>
  {#if canManage}
    <ImportBox
      title={messages.pricetypes.import.title}
      lead={messages.pricetypes.import.leadCustomers}
      run={(f, dry, key) => api.importCustomers(f, dry, key)}
      ondone={load}
      testid="customer-import"
    />
  {/if}
  <form class="max-w-sm" onsubmit={(e) => { e.preventDefault(); void load(); }}>
    <Input type="search" bind:value={query} placeholder={s.search} aria-label={s.search} />
  </form>
  {#if customers.length === 0}
    <p class="text-[14px] text-muted-foreground">{s.empty}</p>
  {:else}
    <Table data-testid="customer-type-table">
      <TableHeader><TableRow><TableHead>{messages.customers.title}</TableHead><TableHead>{s.type}</TableHead></TableRow></TableHeader>
      <TableBody>
        {#each customers as c (c.id)}
          <TableRow>
            <TableCell class="font-medium">{c.name}{c.phone ? ` · ${c.phone}` : ""}</TableCell>
            <TableCell>
              <Select value={typeOf[c.id] ?? ""} disabled={!canManage} aria-label="{s.type} {c.name}" onchange={(e) => change(c.id, e.currentTarget.value)}>
                <option value="">{s.none}</option>
                {#each types as t (t.id)}<option value={t.id}>{t.name}</option>{/each}
              </Select>
            </TableCell>
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</div>
