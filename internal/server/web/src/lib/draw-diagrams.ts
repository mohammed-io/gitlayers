/** A layer's latest draw. The server tracks it, so it is still known after
 * leaving the page or reloading. */
export type DiagramJob = { drawing: boolean; count?: number; error?: string };

export async function diagramJob(projectID: string, layerID: number): Promise<DiagramJob> {
  const res = await fetch(`/api/projects/${projectID}/change-stack/layers/${layerID}/diagrams`);
  if (!res.ok) throw new Error(`Request failed (${res.status})`);
  return (await res.json()) as DiagramJob;
}

/** Draw one layer's diagrams. Resolves to how many were drawn; 0 means the
 * layer has no flow to draw. Rejects with the server's reason. */
export async function drawLayerDiagrams(projectID: string, layerID: number): Promise<number> {
  const res = await fetch(`/api/projects/${projectID}/change-stack/layers/${layerID}/diagrams`, {
    method: "POST",
  });
  const body = (await res.json().catch(() => ({}))) as { count?: number; error?: string };
  if (!res.ok) throw new Error(body.error ?? `Request failed (${res.status})`);
  return body.count ?? 0;
}
