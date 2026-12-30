// Settings is a suffix on the current page's URL (…/settings/providers), so the
// page underneath survives opening, reloading and closing it.

import { appLocation, setAppLocation } from "./location.ts";

export const SETTINGS_TABS = ["models", "providers", "storage", "shortcuts"] as const;
export type SettingsTab = (typeof SETTINGS_TABS)[number];

const SUFFIX = /\/settings(?:\/(models|providers|storage|shortcuts))?\/?(?=$|\?)/;

export function splitSettings(hash: string): { base: string; tab: SettingsTab | null } {
  const match = hash.match(SUFFIX);
  if (!match) return { base: hash, tab: null };
  const base = hash.replace(SUFFIX, "");
  // A bare #/settings link has no page under it; show the projects page.
  return {
    base: base === "" || base === "#" || base === "#/" ? "#/projects" : base,
    tab: (match[1] as SettingsTab | undefined) ?? "models",
  };
}

export function withSettings(hash: string, tab: SettingsTab): string {
  const { base } = splitSettings(hash);
  const [path, query] = (base || "#/projects").split(/\?(.*)/s);
  return `${path.replace(/\/$/, "")}/settings/${tab}${query ? `?${query}` : ""}`;
}

let openedHere = false;

export function openSettings(tab: SettingsTab = "models") {
  openedHere = true;
  setAppLocation(withSettings(appLocation(), tab));
}

/** Switching tabs replaces the entry, so one Back closes settings. */
export function showSettingsTab(tab: SettingsTab) {
  setAppLocation(withSettings(appLocation(), tab), { replace: true });
}

/**
 * Native hosts (the desktop app's Settings… menu item, Cmd+,) dispatch this
 * event on the window. It opens the overlay by changing the hash, so the page
 * underneath stays mounted and nothing reloads.
 */
export const OPEN_SETTINGS_EVENT = "letsreview:open-settings";

export function listenForOpenSettings(target: EventTarget = window): () => void {
  const onOpen = () => openSettings("models");
  target.addEventListener(OPEN_SETTINGS_EVENT, onOpen);
  return () => target.removeEventListener(OPEN_SETTINGS_EVENT, onOpen);
}

export function closeSettings() {
  if (openedHere) window.history.back();
  else setAppLocation(splitSettings(appLocation()).base, { replace: true });
  openedHere = false;
}
