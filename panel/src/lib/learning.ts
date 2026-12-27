/**
 * lightr control-plane design system rules and shared Phase 3+ enums.
 */
export const DESIGN_RULES = {
  surfaces: {
    palette: "neutral-zinc-oklch",
    borders: "hairline-1px-opaque",
    gradients: false,
    shadows: "micro-depth-only",
  },
  typography: {
    sans: "Geist",
    mono: "Geist Mono",
    monoTargets: ["ids", "ports", "domains", "codes", "images", "shas", "env-keys"],
    proseMaxWordsPerLabel: 6,
  },
  controls: {
    icons: "hugeicons-only",
    select: "custom-menu-only",
    destructiveActions: "confirm-dialog",
    majorUpgrades: "preflight-then-confirm",
    secretValues: "masked-with-audited-reveal",
  },
  components: {
    button: {
      choice: "single-color restraint, hairline outline with micro shadow, active scale 0.98, 150ms ease-out",
      loading: "inline spinner preserves width; never swap label to ellipsis",
    },
    badge: {
      choice: "rounded-md hairline outline, 6px semantic dot + mono lowercase state, zero colored pill fills",
    },
    card: {
      choice: "rounded-lg hairline border, restrained micro shadow, zero glows or thick borders",
    },
    input: {
      choice: "crisp border-input, micro shadow, tight 2px focus ring at 25% opacity",
    },
    tabs: {
      choice: "balanced h-9 outer track with p-[3px] inset active indicator and subtle hairline border",
    },
    table: {
      choice: "sticky muted header, horizontal rules only, px-3 alignment, trailing action menu",
    },
    sheet: {
      choice: "right-slide inspector with drawer ease curve and tabbed sections",
    },
  },
  parity: {
    enforceExactEngineSchemas: true,
    noFabricatedFields: true,
    noRawContainerIPs: true,
    serverProxyOnly: "/api/engine/[...path]",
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
