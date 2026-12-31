import { useMutation, useQuery } from "@tanstack/react-query";
import { queryClient } from "./query";

export interface TunnelProvider {
  id: string;
  name: string;
  about: string;
  /** Only the person's own devices can open the link. */
  private: boolean;
  installed: boolean;
  installCommand?: string;
  downloadUrl: string;
}

export interface TunnelStatus {
  state: "off" | "starting" | "on";
  provider?: string;
  url?: string;
  error?: string;
  providers: TunnelProvider[];
}

/** `project` scopes the link to one project; "" means all of them. */
export function tunnelPath(path: string, project: string, provider?: string): string {
  const query = new URLSearchParams();
  if (project) query.set("project", project);
  if (provider) query.set("provider", provider);
  return query.size ? `${path}?${query}` : path;
}

async function request(method: string, path: string): Promise<TunnelStatus> {
  const res = await fetch(path, { method });
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string };
    throw new Error(body.error || `Request failed (${res.status})`);
  }
  return (await res.json()) as TunnelStatus;
}

/**
 * The phone link. Starting answers when the tunnel is up, so there is nothing
 * to poll then. All requests here go to this computer, never to the provider.
 */
export function useTunnel(project: string) {
  const key = ["tunnel", project] as const;
  const status = useQuery({
    queryKey: key,
    queryFn: () => request("GET", tunnelPath("/api/tunnel", project)),
    // Notices a tunnel that died, or a start another tab asked for.
    refetchInterval: (q) =>
      q.state.data?.state === "starting" ? 2_000 : q.state.data?.state === "on" ? 15_000 : false,
  });
  const change = useMutation({
    mutationFn: ({ method, path }: { method: string; path: string; kind: "start" | "stop" | "install" }) =>
      request(method, path),
    onSuccess: (data) => queryClient.setQueryData(key, data),
    onError: () => queryClient.invalidateQueries({ queryKey: key }),
  });
  const pending = change.isPending ? change.variables.kind : undefined;
  return {
    status: status.data,
    error: change.error?.message ?? status.error?.message ?? status.data?.error,
    starting: pending === "start" || status.data?.state === "starting",
    installing: pending === "install",
    start: (provider: string) =>
      change.mutate({ kind: "start", method: "POST", path: tunnelPath("/api/tunnel", project, provider) }),
    stop: () => change.mutate({ kind: "stop", method: "DELETE", path: tunnelPath("/api/tunnel", project) }),
    install: (provider: string) =>
      change.mutate({ kind: "install", method: "POST", path: tunnelPath("/api/tunnel/install", project, provider) }),
  };
}
