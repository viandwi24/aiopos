// Turns the business logo thumbnail into the 1-bit bitmap the printer takes (PAR-01). The picture comes from the image
// loader (Cache API, so it works offline once seen); decoding needs a canvas, which only exists on the device. Any
// failure is null: the receipt then prints without a logo, as before.

import { LOGO_MAX_DOTS, type LogoBitmap, rasterizeLogo } from "@pos/ui/print";
import type { ImageLoader } from "../../api/images";

export async function loadLogoBitmap(
  loader: ImageLoader,
  fileId: string,
  paper: 58 | 80 = 58,
): Promise<LogoBitmap | null> {
  try {
    const url = await loader.thumbUrl(fileId);
    if (!url || typeof document === "undefined") return null;
    const img = new Image();
    img.src = url;
    await img.decode();
    const canvas = document.createElement("canvas");
    canvas.width = img.naturalWidth;
    canvas.height = img.naturalHeight;
    const ctx = canvas.getContext("2d");
    if (!ctx) return null;
    ctx.drawImage(img, 0, 0);
    const px = ctx.getImageData(0, 0, canvas.width, canvas.height);
    return rasterizeLogo(px, LOGO_MAX_DOTS[paper]);
  } catch {
    return null;
  }
}
