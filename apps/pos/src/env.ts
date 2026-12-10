// Environment of the cashier app (SvelteKit 3). The app is a static build (and a Capacitor bundle), so the
// API address is fixed when it is built: `docker build --build-arg PUBLIC_API_URL=...` (apps/pos/Dockerfile).
// PUBLIC_WEB_URL is the web app the digital receipt links point to (same build arg pattern).
import { defineEnvVars } from "@sveltejs/kit/env";

export const variables = defineEnvVars({
  PUBLIC_API_URL: {
    public: true,
    static: true,
    description: "Root of the API without /v1",
    schema: (value) => (value ? value.replace(/\/+$/, "") : "http://localhost:8080"),
  },
  PUBLIC_WEB_URL: {
    public: true,
    static: true,
    description: "Origin of apps/web for digital receipt links ({PUBLIC_WEB_URL}/struk/{token}, CORE-22)",
    schema: (value) => (value ? value.replace(/\/+$/, "") : "http://localhost:5174"),
  },
});
