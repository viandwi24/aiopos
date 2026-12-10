# apps/web: SvelteKit served by Bun. Build from the repo root:
#   docker build -f apps/web/Dockerfile --build-arg PUBLIC_API_URL=https://api.example .
# Contract with apps/web (set up in #10): `bun run --filter @pos/web build` produces apps/web/build/index.js,
# which `bun` can run (svelte-adapter-bun), listening on $PORT.
FROM oven/bun:1.4 AS build
WORKDIR /repo
COPY . .
RUN bun install --frozen-lockfile
# Vite exposes only PUBLIC_* variables to the browser; they are fixed at build time.
ARG PUBLIC_API_URL
ENV PUBLIC_API_URL=${PUBLIC_API_URL}
RUN test -n "$PUBLIC_API_URL" || { echo "PUBLIC_API_URL is required to build this image" >&2; exit 1; }
RUN bun run --filter @pos/web build

FROM oven/bun:1.4-slim
WORKDIR /app
COPY --from=build /repo/apps/web/build ./build
ENV NODE_ENV=production HOST=0.0.0.0 PORT=3000
USER bun
EXPOSE 3000
HEALTHCHECK --interval=15s --timeout=3s --start-period=20s --retries=5 \
  CMD ["bun", "-e", "fetch('http://127.0.0.1:3000/').then(r => process.exit(r.status < 500 ? 0 : 1)).catch(() => process.exit(1))"]
CMD ["bun", "./build/index.js"]
