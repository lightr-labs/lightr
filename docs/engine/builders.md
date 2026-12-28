# Builders

Build detection and execution live in `engine/build/`. All engines implement the `Builder` interface (`Name()`, `Build(ctx, req, log)`) in `detect.go`.

## Auto Detection (`engine/build/detect.go`)

`Detect(repoDir, contextDir, log)` inspects `contextDir` if set (otherwise `repoDir`). If no marker matches at the scan root, it walks subdirectories up to depth `4`, skipping `.git`, `node_modules`, `vendor`, `.next`, `dist`, `target`, `__pycache__`, and `.venv`, choosing the shallowest lexicographical match.

Detection priority:

1. `Dockerfile`, `dockerfile`, or `Containerfile` -> `dockerfile`
2. `nixpacks.toml` -> `nixpacks`
3. Runtime markers (`railpack.json`, `railpack.toml`, `package.json`, `go.mod`, `requirements.txt`, `pyproject.toml`, `composer.json`, `Cargo.toml`, `Gemfile`, `pom.xml`, `build.gradle`, `mix.exs`) -> `railpack`
4. `index.html` in root or `dist`/`build`/`out`/`public` -> `static`
5. Fallback when no marker matches -> `railpack`

Detection emits structured `[stage:detect]` lines into the deployment job stream.

## Implemented Engines

All engines honor `no_cache: true` on deploy requests (`--no-cache` for `dockerfile`, `railpack`, `nixpacks`, and `static`; `--clear-cache` for `buildpacks`).

| Engine | File | Execution Behavior |
| --- | --- | --- |
| `dockerfile` | `docker.go` | Runs `docker buildx build --progress=plain --load` with `cache-key=lightr-<service-id>`, sorted `--build-arg` entries, and automatic `--target` selection when a multi-stage Dockerfile ends in a CI/test/artifact stage |
| `railpack` | `railpack.go` | Two-step flow: (1) `railpack prepare` writing `railpack-plan.json` and `railpack-info.json` with optional `--build-cmd`/`--start-cmd`; (2) `docker buildx build` using `ghcr.io/railwayapp/railpack-frontend`, SHA-256 `secrets-hash`, and BuildKit `--secret id=<key>,env=<key>` passed strictly via process environment |
| `nixpacks` | `nixpacks.go` | Runs `nixpacks build <app-dir> --name <image-tag>` with optional env and command overrides |
| `buildpacks` | `pack.go` | Runs `pack build <image-tag> --path <app-dir> --builder paketobuildpacks/builder-jammy-base` |
| `static` | `static.go` | Generates a temporary Dockerfile based on `caddy:2-alpine` serving the publish dir on port `8080` with `encode zstd gzip` and SPA fallback `try_files {path} /index.html` |
| `image` | `image.go` | Pulls a prebuilt image via the Moby SDK with optional registry authentication |

## Strict FIFO Deploy Queue, Detached Lifecycle & Restart Recovery

- `jobs.Queue` implements a persistent, single-worker (`concurrency = 1`) host-wide FIFO deploy/build queue backed by SQLite (`ORDER BY created_at ASC, rowid ASC`). Only one deploy/build runs on the host at a time.
- Triggering a second project or redeploy while an active job is `building` or `deploying` persists the new job in `queued` (on hold) state with a 1-based `queue_position` instead of running concurrently, rejecting, or superseding earlier queued jobs.
- State lifecycle: `queued` -> `building` (apps) / `deploying` (databases) -> `running` (or `failed` / `cancelled`).
- Both `POST /v1/services/{id}/deploy` (alias `POST /v1/projects/{id}/deploy`) and `POST /v1/services/{id}/start` (alias `POST /v1/projects/{id}/start`, when no container exists yet and a repository URL or image is configured) enqueue a real job on the FIFO worker and emit persisted step-by-step markers (`[stage:start]`, `[stage:prepare]`, `[stage:clone]`, `[stage:pull]`, `[stage:build]`, `[stage:deploy]`, `[stage:ready]`, `[stage:error]`, `[stage:cancelled]`). Any returned error is always persisted to the job log so failed deploys never leave a blank log file.
- Starting a project with no container and neither a repository URL nor a container image returns `400 Bad Request` with an explicit configuration error.
- As soon as the active job finishes (`succeeded`, `failed`, or `cancelled`), the queue worker immediately pops and runs the next `queued` job on a detached `context.Background()`.
- On engine restart, `Runner.Recover` (`core.DB.ReconcileJobsOnRestart`) marks interrupted `running` jobs (all kinds) and non-deploy `queued` jobs as `failed`, while keeping `queued` `deploy`/`rollback` jobs intact. `Queue.Recover` then reloads and resumes them in strict FIFO order using the API server's registered `rebuildDeployJob` callback.
- Explicit cancellation runs through `POST /v1/jobs/{id}/cancel`: queued jobs are removed from the FIFO queue cleanly (`cancelled`) without affecting the active deploy or other queued jobs, while running jobs are cancelled through `Runner.Cancel(jobID)`.
- Default build timeout is `1800s` (configurable via `build_timeout_sec` in `settings`).
- Every builder invocation passes through `build.EnsureWritableBuildEnv`, automatically redirecting `DOCKER_CONFIG`, `HOME`, `XDG_CONFIG_HOME`, and `XDG_CACHE_HOME` to a writable directory (`/var/lib/lightr/builds/.state/*` or `<tmp>/lightr-build-state/*`) whenever the inherited path (e.g. `/root/.docker` under systemd `ProtectHome=yes` / `ProtectSystem=strict`) is read-only.
- Container runtime resources are unconstrained by default (`docker.BuildHostConfig` leaves `Memory`, `MemorySwap`, `NanoCPUs`, `CPUShares`, and `PidsLimit` unset / `0` / `nil`).
- When `auto` is selected, `engine/api/services.go` logs the chosen builder and exact detection reason (`[stage:detect] auto-selected builder=<name> (<reason>)`) before building.
- Optional host CLI builders (`railpack`, `nixpacks`, `pack`) run an explicit `exec.LookPath` preflight check and immediately return an actionable install error referencing `POST /v1/builders/install` if missing.

## CLI Status & On-Demand Install

- `build.Status(ctx)` checks `PATH` and version output for `docker_buildx`, `railpack`, `nixpacks`, and `pack`.
- `build.InstallCmd(name)` enforces a strict allowlist supporting only `railpack`, `nixpacks`, and `pack`.
- `setup/install.sh` installs `railpack` during host bootstrap; `nixpacks` and `pack` remain on-demand through `POST /v1/builders/install`.
