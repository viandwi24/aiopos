import { getContext, setContext } from "svelte";
import { ModuleRegistry } from "./registry.js";

const KEY = Symbol("pos.module-registry");
const EMPTY = new ModuleRegistry();

/** The app layout calls this once; every `<Slot>` below it reads the registry from context. */
export function setModuleRegistry(registry: ModuleRegistry): ModuleRegistry {
  return setContext(KEY, registry);
}

/** Without a registry in context, slots are empty (a screen can be rendered alone, for example in a test). */
export function getModuleRegistry(): ModuleRegistry {
  return getContext<ModuleRegistry | undefined>(KEY) ?? EMPTY;
}
