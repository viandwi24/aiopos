import { uuidv7 } from "../../../ids.js";

// A retry of one item reuses the id it made the first time, so a create that went through but whose answer was lost
// is the same row (the id doubles as the Idempotency-Key). Ids live only for the page's lifetime.
const made = new Map<string, string>();

export function idFor(key: string): string {
  let id = made.get(key);
  if (!id) {
    id = uuidv7();
    made.set(key, id);
  }
  return id;
}

export function forget(prefix: string): void {
  for (const k of made.keys()) if (k.startsWith(prefix)) made.delete(k);
}
