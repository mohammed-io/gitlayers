// Everything the settings overlay reads, loaded when the app starts so that
// opening it renders from the query cache.
import { useEffect, useRef } from "react";
import { useMutation, useQueries, useQuery } from "@tanstack/react-query";
import {
  MODEL_SETTINGS_KEY,
  PROVIDER_IDS,
  fetchModelCatalog,
  fetchModelSettings,
  modelCatalogKey,
  type ProviderID,
} from "./model-settings";
import { queryClient } from "./query";

export type Harness = {
  id: string;
  description: string;
  binary: string;
  binaryPath?: string;
  adapter: string;
  adapterPath?: string;
  version?: string;
  status: string;
  statusDetail: string;
  setupInstructions: string[];
  installable: boolean;
};

export const harnessesQuery = {
  queryKey: ["harnesses"],
  queryFn: async (): Promise<Harness[]> => {
    const res = await fetch("/api/harnesses");
    if (!res.ok) throw new Error(`Could not check providers (${res.status})`);
    return ((await res.json()) as { harnesses: Harness[] }).harnesses;
  },
  staleTime: 30_000,
  gcTime: Infinity,
};

export function prefetchSettings() {
  void queryClient.prefetchQuery({ queryKey: MODEL_SETTINGS_KEY, queryFn: fetchModelSettings, gcTime: Infinity });
  void queryClient.prefetchQuery(harnessesQuery);
  PROVIDER_IDS.forEach(
    (provider) =>
      void queryClient.prefetchQuery({
        queryKey: modelCatalogKey(provider),
        queryFn: () => fetchModelCatalog(provider),
        gcTime: Infinity,
      }),
  );
}

/** Providers that can run a review now. All of them until the check lands. */
export function useReadyProviders(): readonly ProviderID[] {
  const harnesses = useQuery(harnessesQuery).data;
  return harnesses ? PROVIDER_IDS.filter((id) => harnesses.some((h) => h.id === id && h.status === "ready")) : PROVIDER_IDS;
}

export function useInstallAdapter() {
  return useMutation({
    mutationFn: async (id: ProviderID) => {
      const res = await fetch(`/api/harnesses/${id}/install`, { method: "POST" });
      if (!res.ok) throw new Error((await res.text()).trim() || `Install failed (${res.status})`);
      // Skip the server's cached "adapter missing" model list.
      queryClient.setQueryData(modelCatalogKey(id), await fetchModelCatalog(id, { refresh: true }));
      await queryClient.invalidateQueries({ queryKey: harnessesQuery.queryKey });
    },
  });
}

const REFRESH_MS = 30_000;

/** What, if it changes, makes a provider's model list out of date. */
const setupOf = (h: Harness) => [h.status, h.version, h.binaryPath, h.adapterPath].join("|");

/**
 * Keeps settings data current for as long as the caller is mounted. Lists are
 * re-read every 30s (the server may answer from its cache); a provider whose
 * setup changed is asked again straight away.
 */
export function useLiveSettings() {
  const harnesses = useQuery({ ...harnessesQuery, refetchInterval: REFRESH_MS }).data;
  useQueries({
    queries: [
      { queryKey: MODEL_SETTINGS_KEY, queryFn: fetchModelSettings, refetchInterval: REFRESH_MS, gcTime: Infinity },
      ...PROVIDER_IDS.map((provider) => ({
        queryKey: modelCatalogKey(provider),
        queryFn: () => fetchModelCatalog(provider),
        refetchInterval: REFRESH_MS,
        gcTime: Infinity,
      })),
    ],
  });
  const seen = useRef(new Map<string, string>());
  useEffect(() => {
    harnesses?.forEach((harness) => {
      const next = setupOf(harness);
      const before = seen.current.get(harness.id);
      seen.current.set(harness.id, next);
      const provider = PROVIDER_IDS.find((id) => id === harness.id);
      if (before === undefined || before === next || !provider) return;
      void fetchModelCatalog(provider, { refresh: true })
        .then((catalog) => queryClient.setQueryData(modelCatalogKey(provider), catalog))
        // The next 30s read retries; the old list stays meanwhile.
        .catch(() => {});
    });
  }, [harnesses]);
}
