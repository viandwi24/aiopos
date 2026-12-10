import { product } from "@pos/config/product";
import { json } from "@sveltejs/kit";
import type { RequestHandler } from "./$types";

// Built from the product config at build time, so the name is written in one place only.
export const prerender = true;

export const GET: RequestHandler = () =>
  json(
    {
      name: product.name,
      short_name: product.shortName,
      lang: "id",
      start_url: "/",
      scope: "/",
      display: "standalone",
      orientation: "any",
      theme_color: product.themeColor,
      background_color: product.backgroundColor,
      icons: [
        { src: "/icons/icon-192.png", sizes: "192x192", type: "image/png" },
        { src: "/icons/icon-512.png", sizes: "512x512", type: "image/png" },
        { src: "/icons/icon-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
        { src: "/icons/icon.svg", sizes: "any", type: "image/svg+xml" },
      ],
    },
    { headers: { "content-type": "application/manifest+json" } },
  );
