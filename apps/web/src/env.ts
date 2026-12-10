// Environment of the web app (SvelteKit 3). `PUBLIC_API_URL` is read when the server starts, so one
// build runs against any API (`.env.example`). The browser gets it from `$app/env/public`.
import { defineEnvVars } from "@sveltejs/kit/env";

export const variables = defineEnvVars({
  PUBLIC_API_URL: {
    public: true,
    description: "Root of the API without /v1",
    schema: (value) => (value ? value.replace(/\/+$/, "") : "http://localhost:8080"),
  },
});
