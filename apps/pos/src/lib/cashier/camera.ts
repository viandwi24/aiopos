// Camera barcode scanning with the browser's own BarcodeDetector (free, no library to ship, works offline).
// It exists in Chrome and Edge on Android and ChromeOS; where it is missing the screen says so and the
// keyboard scanner and search keep working. Loaded only when the cashier opens the camera.

export type CameraErrorKind = "unsupported" | "denied" | "no_camera" | "failed";

interface DetectedBarcode {
  rawValue: string;
}
interface BarcodeDetectorLike {
  detect(source: HTMLVideoElement): Promise<DetectedBarcode[]>;
}
interface BarcodeDetectorCtor {
  new (options?: { formats?: string[] }): BarcodeDetectorLike;
  getSupportedFormats?: () => Promise<string[]>;
}

const RETAIL_FORMATS = ["ean_13", "ean_8", "upc_a", "upc_e", "code_128", "code_39", "qr_code"];

function detectorCtor(): BarcodeDetectorCtor | undefined {
  return (globalThis as unknown as { BarcodeDetector?: BarcodeDetectorCtor }).BarcodeDetector;
}

export function cameraSupported(): boolean {
  return (
    detectorCtor() !== undefined &&
    typeof navigator !== "undefined" &&
    typeof navigator.mediaDevices?.getUserMedia === "function"
  );
}

/** The camera sees the same barcode on every frame: ignore a repeat of the same code inside the window. */
export class Deduper {
  private code = "";
  private at = Number.NEGATIVE_INFINITY;

  constructor(private readonly windowMs = 2000) {}

  accept(code: string, now: number): boolean {
    if (code === this.code && now - this.at < this.windowMs) {
      this.at = now; // still in front of the camera: keep the window open
      return false;
    }
    this.code = code;
    this.at = now;
    return true;
  }
}

export function errorKind(error: unknown): CameraErrorKind {
  const name = (error as { name?: string } | null)?.name ?? "";
  if (name === "NotAllowedError" || name === "SecurityError") return "denied";
  if (name === "NotFoundError" || name === "OverconstrainedError" || name === "DevicesNotFoundError")
    return "no_camera";
  return "failed";
}

export interface CameraHandle {
  stop(): void;
}

/**
 * Open the rear camera in `video` and call `onCode` once per scanned code.
 * Throws a CameraErrorKind string when it cannot start.
 */
export async function startCamera(
  video: HTMLVideoElement,
  onCode: (code: string) => void,
  intervalMs = 250,
): Promise<CameraHandle> {
  const Detector = detectorCtor();
  if (!Detector || !cameraSupported()) throw "unsupported" satisfies CameraErrorKind;

  let stream: MediaStream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: { ideal: "environment" } },
      audio: false,
    });
  } catch (e) {
    throw errorKind(e);
  }

  let stopped = false;
  const stop = () => {
    stopped = true;
    for (const track of stream.getTracks()) track.stop();
    video.srcObject = null;
  };

  try {
    const supported = (await Detector.getSupportedFormats?.()) ?? RETAIL_FORMATS;
    const formats = RETAIL_FORMATS.filter((f) => supported.includes(f));
    const detector = new Detector(formats.length > 0 ? { formats } : undefined);
    video.srcObject = stream;
    await video.play();

    const dedupe = new Deduper();
    const tick = async () => {
      if (stopped) return;
      try {
        if (video.readyState >= 2) {
          for (const found of await detector.detect(video)) {
            const code = found.rawValue.trim();
            if (code && dedupe.accept(code, performance.now())) onCode(code);
          }
        }
      } catch {
        // one bad frame is not worth closing the camera
      }
      if (!stopped) setTimeout(tick, intervalMs);
    };
    void tick();
  } catch (e) {
    stop();
    throw errorKind(e);
  }
  return { stop };
}
