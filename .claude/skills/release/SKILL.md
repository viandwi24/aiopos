---
name: release
description: Prepare or check a release of api, pos or web. Use when asked to release, deploy, tag, or check what is in production.
---

# Release

Releases are automated by release-please (`docs/decisions/0016-branching-and-releases.md`).

1. Commits on `main` are Conventional Commits; `feat` bumps minor, `fix` bumps patch, `!` major.
   Do not hand-edit `CHANGELOG.md` or `.release-please-manifest.json`.
2. release-please keeps one release PR per component (`api`, `pos`, `web`). Review its changelog:
   it becomes the release notes. Rewrite user-facing notes in Indonesian for pilot businesses.
3. Merging the release PR tags `api-vX.Y.Z` etc. Tags trigger `deploy-api.yml` / `android.yml`.
4. Before approving production: migrations in this release are expand-only; `minSupportedVersion`
   still covers cashier apps in the field; rollback plan is written in the release PR.
5. After deploy: `GET /health` must show the new `version` and `commit`. If not, the deploy failed.
