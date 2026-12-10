// The sound of a new QR order: two short tones from the browser's own audio, no file and no dependency. A browser that
// blocks audio until the cashier has touched the page just stays silent; the toast and the chip still tell.
const MUTE_KEY = "pos.qrOrder.mute";

export function chimeMuted(): boolean {
  try {
    return localStorage.getItem(MUTE_KEY) === "1";
  } catch {
    return false;
  }
}

export function setChimeMuted(muted: boolean): void {
  try {
    if (muted) localStorage.setItem(MUTE_KEY, "1");
    else localStorage.removeItem(MUTE_KEY);
  } catch {
    // Storage blocked: the choice lasts until the page closes (nothing to keep).
  }
}

let context: AudioContext | null = null;

/** Plays the chime unless muted. Never throws. */
export function playChime(): void {
  if (chimeMuted() || typeof AudioContext === "undefined") return;
  try {
    context ??= new AudioContext();
    const ctx = context;
    if (ctx.state === "suspended") void ctx.resume();
    const start = ctx.currentTime;
    for (const [i, hz] of [880, 1175].entries()) {
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.frequency.value = hz;
      osc.connect(gain);
      gain.connect(ctx.destination);
      const at = start + i * 0.16;
      gain.gain.setValueAtTime(0.0001, at);
      gain.gain.exponentialRampToValueAtTime(0.25, at + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, at + 0.14);
      osc.start(at);
      osc.stop(at + 0.15);
    }
  } catch {
    // No audio device or the browser refused: silent is fine.
  }
}
