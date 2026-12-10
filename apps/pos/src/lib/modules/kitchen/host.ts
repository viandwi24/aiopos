// What the kitchen module reads from the cashier's module host (lib/cashier/module-host.svelte.ts).
import type { PrintTransport } from "@pos/ui/print";
import type { ModuleHost } from "../../cashier/module-host.svelte";

/** Who is signed in on this device (`memberships.id`), for `actor_id` of a mutation. */
export async function actorId(host: ModuleHost): Promise<string | null> {
  return (await host.session())?.membership_id ?? null;
}

export const timeZone = (host: ModuleHost): string => host.state().settings?.timezone ?? "Asia/Jakarta";

/** The live printer, or undefined while none is chosen (the screen then says "Printer belum dipilih"). */
export const printerOf = (host: ModuleHost): PrintTransport | undefined => host.printer?.();
