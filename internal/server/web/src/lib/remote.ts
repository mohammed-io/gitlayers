// A page opened through the phone link. It gets no server-sent events (quick
// tunnels cannot carry them) and limited requests, so it polls, and polls less
// often. This only shapes traffic: the server decides what a phone may do.

const TUNNEL_DOMAINS = [".trycloudflare.com", ".ts.net"];

export const isRemoteHost = (hostname: string): boolean =>
  TUNNEL_DOMAINS.some((domain) => hostname.endsWith(domain));

export const isRemote = isRemoteHost(globalThis.location?.hostname ?? "");

const REMOTE_FLOOR_MS = 10_000;

/** A poll interval: as asked on this computer, at least 10s on a phone. */
export const pollEvery = (ms: number, remote: boolean = isRemote): number =>
  remote ? Math.max(ms, REMOTE_FLOOR_MS) : ms;
