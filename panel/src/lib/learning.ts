/**
 * Recorded UI/UX craft decisions synthesized from reference studies:
 * coss.com/ui, designs.here, bencho.dev, ui.spectrumhq.in, magicui.design.
 * Reused across Phase 3+ control-plane modules.
 */
export const DESIGN_RULES = {
  surfaces: {
    palette: "neutral-zinc-oklch",
    borders: "hairline-1px",
    gradients: false,
    shadows: "minimal",
  },
  typography: {
    sans: "Geist",
    mono: "Geist Mono",
    monoTargets: ["ids", "ports", "domains", "codes", "images", "shas", "env-keys"],
    proseMaxWordsPerLabel: 6,
  },
  controls: {
    icons: "hugeicons-only",
    select: "shadcn-radix-only",
    destructiveActions: "confirm-dialog",
    majorUpgrades: "preflight-then-confirm",
    secretValues: "masked-with-audited-reveal",
  },
  layout: {
    tables: "horizontal-rules-sticky-head-trailing-actions",
    inspectors: "right-slide-sheet-with-tabs",
    statusDots: "6px-semantic-dot-with-label",
    emptyStates: "icon-title-single-action",
  },
  motion: {
    easeUi: [0.23, 1, 0.32, 1] as const,
    easeDrawer: [0.32, 0.72, 0, 1] as const,
    maxUiMs: 220,
    pressScale: 0.98,
    reducedMotion: "user",
  },
  networking: {
    internalEndpointFormat: "<code>:<port>",
    hardcodedIPs: false,
  },
} as const;

export const BUILD_ENGINES = [
  "auto",
  "dockerfile",
  "railpack",
  "nixpacks",
  "buildpacks",
  "static",
  "image",
] as const;

export type BuildEngine = (typeof BUILD_ENGINES)[number];

export const RULE_KINDS = [
  "rate_limit",
  "cors",
  "compress",
  "security_headers",
  "strip_prefix",
  "add_prefix",
  "redirect_regex",
  "basic_auth",
  "ip_filter",
  "forward_auth",
  "body_limit",
  "maintenance_mode",
  "custom_headers",
] as const;

export const TLS_MODES = ["auto", "custom", "dns01"] as const;
export type TLSMode = (typeof TLS_MODES)[number];
