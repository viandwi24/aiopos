// Camera scanning for the admin with the browser's own BarcodeDetector (free, no library). Chrome and Edge on
// Android and ChromeOS have it; elsewhere the screen says so and typing or pasting keep working. IMEI labels are
// usually Code 128 barcodes. The cashier has its own twin (apps/pos/src/lib/cashier/camera.ts): apps do not import each other.

export type ScanError = "unsupported" | "denied" | "no_camera" | "failed";

interface Detected {
  rawValue: string;
}
interface DetectorLike {
  detect(source: HTMLVideoElement): Promise<Detected[]>;
}
interface DetectorCtor {
  new (options?: { formats?: string[] }): DetectorLike;
  getSupportedFormats?: () => Promise<string[]>;
}

const FORMATS = ["code_128", "code_39", "ean_13", "qr_code"];

const ctor = (): DetectorCtor | undefined =>
  (globalThis as unknown as { BarcodeDetector?: DetectorCtor }).BarcodeDetector;

export function scanSupported(): boolean {
  return (
    ctor() !== undefined &&
    typeof navigator !== "undefined" &&
    typeof navigator.mediaDevices?.getUserMedia === "function"
  );
}

function kind(error: unknown): ScanError {
  const name = (error as { name?: string } | null)?.name ?? "";
  if (name === "NotAllowedError" || name === "SecurityError") return "denied";
  if (name === "NotFoundError" || name === "OverconstrainedError") return "no_camera";
  return "failed";
}

/** Open the rear camera in `video` and call `onCode` once per new code (the same code is ignored for 2 seconds). */
export async function startScan(
  video: HTMLVideoElement,
  onCode: (code: string) => void,
): Promise<{ stop(): void }> {
  const Detector = ctor();
  if (!Detector || !scanSupported()) throw "unsupported" satisfies ScanError;
  let stream: MediaStream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: { ideal: "environment" } },
      audio: false,
    });
  } catch (e) {
    throw kind(e);
  }
  let stopped = false;
  const stop = () => {
    stopped = true;
    for (const t of stream.getTracks()) t.stop();
    video.srcObject = null;
  };
  try {
    const supported = (await Detector.getSupportedFormats?.()) ?? FORMATS;
    const formats = FORMATS.filter((f) => supported.includes(f));
    const detector = new Detector(formats.length > 0 ? { formats } : undefined);
    video.srcObject = stream;
    await video.play();
    let last = "";
    let at = Number.NEGATIVE_INFINITY;
    const tick = async () => {
      if (stopped) return;
      try {
        if (video.readyState >= 2) {
          for (const f of await detector.detect(video)) {
            const code = f.rawValue.trim();
            const now = performance.now();
            if (code && !(code === last && now - at < 2000)) onCode(code);
            if (code) {
              last = code;
              at = now;
            }
          }
        }
      } catch {
        // one bad frame is not worth closing the camera
      }
      if (!stopped) setTimeout(tick, 250);
    };
    void tick();
  } catch (e) {
    stop();
    throw kind(e);
  }
  return { stop };
}
