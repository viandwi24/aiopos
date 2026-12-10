# Build from the repo root: docker build -f apps/api/Dockerfile --build-arg VERSION=... --build-arg COMMIT=... .
FROM golang:1.24 AS build
WORKDIR /src/apps/api
COPY apps/api/go.mod apps/api/go.sum* ./
RUN go mod download
COPY apps/api/ ./
ARG VERSION=dev
ARG COMMIT=unknown
# When COMMIT is not passed (Dokploy does not set it), read the SHA from the build context's .git
# (HEAD + refs only, see .dockerignore). It stays in this stage; the final image has no .git.
COPY scripts/git-sha.sh /git-meta/git-sha.sh
COPY .gi[t] /git-meta/.git
RUN c="${COMMIT}"; [ "$c" != unknown ] || c="$(sh /git-meta/git-sha.sh /git-meta/.git)"; \
    CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X pos/api/internal/platform/buildinfo.Version=${VERSION} -X pos/api/internal/platform/buildinfo.Commit=${c}" \
    -o /out/api ./cmd/api
# Demo data for dev and staging (apps/api/cmd/seed/README.md). It refuses to run when APP_ENV=production.
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/seed ./cmd/seed
# Probe for the container HEALTHCHECK (the final image has no shell, curl or wget).
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/healthcheck ./cmd/healthcheck
RUN mkdir -p /out/pos-files

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
# Migrations ship with the binary: the server applies them on start (MIGRATE_ON_START) and /readyz
# stays 503 until every one is applied.
COPY db/migrations /db/migrations
ENV MIGRATIONS_DIR=/db/migrations
COPY --from=build /out/healthcheck /healthcheck
COPY --from=build /out/seed /seed
# Uploaded photos and logos (STORAGE_DRIVER=local): the directory is owned by the non-root user, so a fresh named volume
# mounted here inherits that and the server can write to it.
COPY --from=build --chown=65532:65532 /out/pos-files /var/lib/pos-files
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/api"]
