// Asks the browser to keep this site's data, every time the app opens (issue #128), and keeps the answer for the
// device info screen. A refusal is not an error: the screen says "can be deleted" and the warnings do the rest.
import { type PersistState, requestPersistentStorage } from "@pos/sync";

export type StorageState = PersistState | "checking";

class Persistence {
  state = $state<StorageState>("checking");
}

export const persistence = new Persistence();

/** Call once when the app opens. Safe to call again; the last answer wins. */
export async function ensurePersistent(
  ask: () => Promise<PersistState> = () => requestPersistentStorage(),
): Promise<PersistState> {
  const answer = await ask();
  persistence.state = answer;
  return answer;
}
