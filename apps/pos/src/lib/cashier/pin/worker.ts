// Web Worker entry: runs the argon2id check off the main thread so the screen stays alive (about 0.1 to 0.7 s
// per PIN on a cheap tablet). Imported only through worker-client.ts.

import { checkPin } from "./argon";

export interface PinRequest {
  id: number;
  pin: string;
  phc: string;
}
export interface PinReply {
  id: number;
  result: ReturnType<typeof checkPin>;
}

self.onmessage = (event: MessageEvent<PinRequest>) => {
  const { id, pin, phc } = event.data;
  const reply: PinReply = { id, result: checkPin(pin, phc) };
  self.postMessage(reply);
};
