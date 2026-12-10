# apps/pos: static cashier app behind nginx (the same build is wrapped by Capacitor for Android).
#   docker build -f apps/pos/Dockerfile --build-arg PUBLIC_API_URL=https://api.example --build-arg PUBLIC_WEB_URL=https://web.example
#     [--build-arg VITE_POS_PRINTER_SIM=1] [--build-arg VITE_POS_BENCH=1] .
# Contract with apps/pos (set up in #10): `bun run --filter @pos/pos build` produces apps/pos/build/
# (adapter-static with an index.html fallback).
FROM oven/bun:1.4 AS build
WORKDIR /repo
COPY . .
RUN bun install --frozen-lockfile
ARG PUBLIC_API_URL
ENV PUBLIC_API_URL=${PUBLIC_API_URL}
# Origin of apps/web for digital receipt links (CORE-22); without it links point at http://localhost:5174.
ARG PUBLIC_WEB_URL
ENV PUBLIC_WEB_URL=${PUBLIC_WEB_URL}
# Optional, off by default: 1 adds the simulated printer and receipt preview (staging demo, no demo catalog).
ARG VITE_POS_PRINTER_SIM=
ENV VITE_POS_PRINTER_SIM=${VITE_POS_PRINTER_SIM}
# Optional, off by default: 1 adds the hidden /bench/pin PIN speed page and its worker (#21). A release build has neither.
ARG VITE_POS_BENCH=
ENV VITE_POS_BENCH=${VITE_POS_BENCH}
RUN test -n "$PUBLIC_API_URL" || { echo "PUBLIC_API_URL is required to build this image" >&2; exit 1; }
RUN bun run --filter @pos/pos build

FROM nginxinc/nginx-unprivileged:1.28-alpine
COPY apps/pos/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /repo/apps/pos/build /usr/share/nginx/html
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=5 \
  CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/health"]
