import { useSyncExternalStore } from "react";
import { parseHash, type Route } from "./types";
import { appLocation, setAppLocation, subscribeLocation } from "./lib/location";


/** Reactive hash route — subscribes via useSyncExternalStore (no React effects). */
export function useRoute(): Route {
  const hash = useSyncExternalStore(subscribeLocation, appLocation, appLocation);
  return parseHash(hash);
}

export function navigate(hash: string) {
  if (appLocation() === hash) return;
  setAppLocation(hash);
}
