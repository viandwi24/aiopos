// The short sound when a QRIS payment comes in (PAR-19, device setting `qris_sound`, on by default). Two quick tones
// from the browser's own audio: no file, no dependency. The choice belongs to this tablet (localStorage), like the QR
// order chime. A browser that blocks audio until the page was touched just stays silent; the green "lunas" notice still
// shows on screen.
const KEY = "pos.qris_sound";

/** Default true: only an explicit "0" turns it off. */
export function qrisSoundOn(storage: Pick<Storage, "getItem"> | undefined = safeStorage()): boolean {
  try {
    return storage?.getItem(KEY) !== "0";
  } catch {
    return true;
  }
}

export function setQrisSound(
  on: boolean,
  storage: Pick<Storage, "setItem" | "removeItem"> | undefined = safeStorage(),
): void {
  try {
    if (on) storage?.removeItem(KEY);
    else storage?.setItem(KEY, "0");
  } catch {
    // Storage blocked: the choice lasts until the page closes.
  }
}

function safeStorage(): Storage | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined;
  }
}

/** The notes of the sound: a rising pair, 0.12 s each. Exported so a test can pin them. */
export const QRIS_TONES = [988, 1319] as const;

let context: AudioContext | null = null;

/** Plays the sound unless the device setting is off. Never throws and never blocks the sale. */
export function playQrisSound(): void {
  if (!qrisSoundOn() || typeof AudioContext === "undefined") return;
  try {
    context ??= new AudioContext();
    const ctx = context;
    if (ctx.state === "suspended") void ctx.resume();
    const start = ctx.currentTime;
    for (const [i, hz] of QRIS_TONES.entries()) {
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.frequency.value = hz;
      osc.connect(gain);
      gain.connect(ctx.destination);
      const at = start + i * 0.13;
      gain.gain.setValueAtTime(0.0001, at);
      gain.gain.exponentialRampToValueAtTime(0.3, at + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, at + 0.12);
      osc.start(at);
      osc.stop(at + 0.13);
    }
  } catch {
    // No audio device or the browser refused: silent is fine.
  }
}
