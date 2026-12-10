// The one place that names the worker file (Vite bundles it from this exact `new Worker(new URL(...))` shape).
// It is a separate file so tests, which have no Vite, never import it.

import { type PinVerifier, type WorkerLike, workerVerifier } from "./verifier";

export function createPinVerifier(): PinVerifier {
  return workerVerifier(
    () => new Worker(new URL("./worker.ts", import.meta.url), { type: "module" }) as unknown as WorkerLike,
  );
}
