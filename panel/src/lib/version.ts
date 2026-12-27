export function getPanelVersion(): string {
  const fromBuild = process.env.NEXT_PUBLIC_PANEL_VERSION?.trim();
  return fromBuild && fromBuild.length > 0 ? fromBuild : "0.0.0-dev";
}
