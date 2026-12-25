# Development

## Build from source

From the repository root, with Go, Node.js, and npm installed:

```bash
cd frontend
npm ci
npm run build
cd ..
GOEXPERIMENT=simd go build -o gooru ./cmd/gooru
./gooru serve --print-default-config > serve.yaml
```

`GOEXPERIMENT=simd` lets smart search use the processor's vector instructions. Without it everything works, but smart search is about ten times slower.

Run Gooru from the repository root so it finds `frontend/build`. Rebuild the frontend after making changes to it. See [first run](SERVE.md#first-run) to create a library and admin account, or [optional build tags](#optional-build-tags) for libvips support.

## Backend

```bash
go build ./...
go test ./...
```

Run a local server with:

```bash
go run ./cmd/gooru serve --config serve.yaml
```

The module needs Go 1.27.

## Frontend

```bash
cd frontend
npm ci
npm run check
npm run test:unit
npm run dev
```

The Vite development server is for frontend work. The production application is a static build served by the Go server.

Run end-to-end tests with:

```bash
npm run test:e2e
```

## Build the production frontend

```bash
cd frontend
npm run build
```

The output is `frontend/build`.

## OpenAPI workflow

`docs/openapi.yaml` is the source of truth for the public HTTP contract.

After changing endpoint shapes:

```bash
cd frontend
npm run generate:api
```

Commit the regenerated `src/lib/api/openapi.ts` together with the OpenAPI change. Go tests also parse the specification to catch drift.

## Logging policy

Server logs are structured text written to stderr. Levels are `debug`, `info`, `warn`, and `error`.

Logging should describe operational events without copying sensitive or library-specific content into logs. In particular, avoid passwords, session/CSRF values, request bodies, raw query strings, concrete media URL paths, filesystem paths, filenames, tags/search expressions, and unbounded error strings that may embed them.

Prefer fixed event names, route patterns, opaque IDs when correlation is necessary, bounded counts, statuses, and durations.

## Optional build tags

### FUSE virtual filesystem

```bash
GOEXPERIMENT=simd go build -tags fuse -o gooru ./cmd/gooru
```

Requires the platform's FUSE development/runtime support.

### libvips thumbnails

```bash
GOEXPERIMENT=simd go build -tags govips -o gooru ./cmd/gooru
```

Requires libvips development files at build time and the shared library at runtime.

The packages are built with this tag. To run the tests the same way, with everything they need from Nix:

```bash
nix develop --command go test -tags govips ./internal/serve/... ./cmd/...
```

## Releases

`develop` is the integration branch. `main` only ever holds released versions, because NixOS users track it; do not push to it by hand. Add notes under **Unreleased** in `CHANGELOG.md` as changes land.

To release what is on `origin/develop`:

```bash
scripts/release.sh 0.3.0
```

The script:

1. waits for the tests of `develop` and stops if they fail;
2. pushes `candidate/v0.3.0`: `develop` with the new version, its notes and the stable Nix channel, merged into `main`;
3. waits for the [Release workflow](../.github/workflows/release.yml), which builds and checks the Debian, portable and Nix packages from that commit once, uploads the Nix packages to Cachix and drafts the GitHub release;
4. moves `main`, `develop` and the tag in one push, and publishes the draft.

Until step 4, nothing users can see changes. If something fails, fix `develop` and run the same command again; if nothing on `develop` changed, it continues with the same candidate and repeats only the failed jobs. Published tags never move.

The script needs `git`, `node` and a logged-in `gh`. To check all packages without a release, run the Release workflow by hand on any branch: `gh workflow run release.yml --ref develop`.
