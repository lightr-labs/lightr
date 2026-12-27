# Panel Status

The decoupled frontend workspace (`panel/`) is **implemented and active** at version `1.0.0` alongside the headless Go control engine (`engine/`).

## Stack & Architecture

- **Framework**: Next.js 16 (App Router, Turbopack), React 19, TypeScript, Tailwind CSS v4.
- **Data & Forms**: TanStack Query v5, `openapi-fetch` (typed from `engine/` OpenAPI 3.1 schema into `panel/src/lib/api/schema.d.ts`), React Hook Form + Zod.
- **UI & Media**: Radix UI primitives, HugeIcons (`@hugeicons/react` and `@hugeicons/core-free-icons`), bundled local colored SVG logos under `panel/public/logos/` (databases, storage/DNS, Git/auth providers, runtimes, and templates), and uploaded/URL-linked organization logo and user avatar images with initials fallback.
- **Terminal & Realtime**: `@xterm/xterm` + `@xterm/addon-fit` over ticket-authenticated WebSockets, SSE/NDJSON live streams scoped to active views (no global always-on sockets), and clean teardown on navigation.

## Security Boundary

- All browser API requests route strictly through the server-side BFF proxy at `panel/src/app/api/engine/[...path]/route.ts` with persistent HTTP connection pooling, buffered body forwarding with exact `Content-Length`, same-origin enforcement, and a `300s` timeout for long-running pulls, deploys, and backups.
- Interactive WebSocket sessions authenticate via `panel/src/app/api/ws/route.ts` exchanging session cookies for short-lived one-time tickets (`POST /v1/auth/ws-ticket`).
- `API_KEY`, `API_URL`, and `PANEL_URL` remain strictly server-side environment variables and are never exposed via `NEXT_PUBLIC_*`.

## Layout, Navigation & Routes

- **Org-Scoped Routing**: Workspaces resolve cleanly under `panel/src/app/[slug]/` with legacy top-level redirects so existing bookmarks never 404.
- **Uniform Full-Width Geometry**: One outer container padding rule (`p-5 sm:p-6`) lives strictly in the org shell `<main>` container (`panel/src/components/shell/shell.tsx`). Every org route, form, settings tab, and resource page spans 100% of that container width using balanced responsive multi-column grids with zero page-level `max-w-*` or `mx-auto` caps.
- **Permanent Sidebar**: Organized into `Overview` plus `Workspace` (`Projects`, `Workloads`, `Databases`, `Domains`, `Templates`), `Operations` (`Monitoring`, `Backups`, `Jobs`, `Storage`, `Nodes`, `Firewall`, `Migration`), and `Admin` (`Team`, `Settings`), with the user profile menu anchored cleanly in the bottom-left footer and engine status/version metadata inside the topbar connected popover.
- **Unified Settings**: `General`, `Git`, `Notifications` (including Resend email configuration, event workflows, and delivery outbox log/retry), `Team`, `Security`, `Audit`, `Engine`, and `System`.
- **Resource Workspaces**: Dedicated full-width creation forms (`/[slug]/workloads/new`, `/[slug]/databases/new`) with connected Git repo/branch selectors and live official database versions, plus cohesive detail pages (`/[slug]/databases/[id]`, `/[slug]/workloads/[id]`) featuring contextual header actions, inline automatic DNS/CAA verification, external TCP access toggle for databases, dark log viewer, DB console / shell terminal switcher, env/mount editors, and lifecycle controls.

## Hygiene Guarantees

- Single-word lowercase filenames under `panel/src/`.
- Single icon library (HugeIcons only), zero native HTML `<select>` elements, zero `NEXT_PUBLIC_API_KEY` leaks, and zero external reference attributions.
