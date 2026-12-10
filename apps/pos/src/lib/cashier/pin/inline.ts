// The PIN check on the calling thread. Tests only: the app never imports this file (see workerVerifier).

import { checkPin } from "./argon";
import type { PinVerifier } from "./verifier";

export const inlineVerifier: PinVerifier = {
  async check(pin, phc) {
    return checkPin(pin, phc);
  },
};
