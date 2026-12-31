import { useEffect, useRef } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { Diagram, Screens } from "../../types";
import { LayerScreens } from "./LayerScreens";
import { diagramJob, drawLayerDiagrams } from "../../lib/draw-diagrams";
import { queryClient, useProjectID } from "../../lib/query";
import { pollEvery } from "../../lib/remote.ts";
import { IconDiagram, IconSpinner } from "../../ui/icons";
import { DiagramsView } from "./DiagramsView";
import { control, quietControl } from "../../ui/kit";

/** One layer's diagrams, with a button that draws them for this layer only.
 * Mount with key={layerID} so a result never carries over to another layer. */
export function LayerDiagrams({ layerID, diagrams, screens }: { layerID: number; diagrams: Diagram[]; screens?: Screens }) {
  const projectID = useProjectID();
  const jobKey = ["diagram-job", projectID, layerID];
  const job = useQuery({
    queryKey: jobKey,
    queryFn: () => diagramJob(projectID!, layerID),
    enabled: !!projectID,
    staleTime: 0,
    refetchInterval: (query) => (query.state.data?.drawing ? pollEvery(2000) : false),
  });
  const draw = useMutation({
    mutationFn: () => drawLayerDiagrams(projectID!, layerID),
    onMutate: () => queryClient.setQueryData(jobKey, { drawing: true }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: jobKey }),
  });
  const drawing = draw.isPending || !!job.data?.drawing;
  // A draw started before this page was opened has no mutation to tell us it
  // finished, so reload the layer whenever a draw stops.
  const wasDrawing = useRef(false);
  useEffect(() => {
    if (wasDrawing.current && !drawing) queryClient.invalidateQueries({ queryKey: ["layer"] });
    wasDrawing.current = drawing;
  }, [drawing]);
  const failure = drawing ? undefined : (draw.error?.message ?? job.data?.error);
  const empty = diagrams.length === 0 && !screens;
  const button = (
    <button
      type="button"
      disabled={!projectID || drawing}
      onClick={() => draw.mutate()}
      className={
        empty
          ? `${control} border-[#cbb6ff]/40 bg-[#cbb6ff]/[0.14] text-[#cbb6ff] enabled:hover:bg-[#cbb6ff] enabled:hover:text-ink-900`
          : quietControl
      }
    >
      {drawing ? <IconSpinner size={13} /> : <IconDiagram size={13} />}
      {drawing ? "Drawing this layer…" : empty ? "Generate diagram for this layer" : "Redraw this layer"}
    </button>
  );
  const status = failure ? (
    <p role="alert" className="text-xs text-crit">{failure}</p>
  ) : !drawing && job.data?.count === 0 ? (
    <p role="status" className="text-xs text-txt-mid">
      {empty ? "Nothing to draw: a diagram would not add to reading this layer." : "Nothing new to draw, so the diagrams are unchanged."}
    </p>
  ) : null;

  if (empty) {
    return (
      <div className="mx-3 mb-6 flex flex-col items-center gap-3 rounded-lg border border-ink-700 bg-ink-900 px-4 py-12 text-center sm:mx-4">
        <p className="text-sm text-txt-lo">No diagrams in this layer yet.</p>
        {button}
        {status}
      </div>
    );
  }
  return (
    <>
      <div className="mx-3 mb-3 flex flex-wrap items-center justify-end gap-3 sm:mx-4">
        {status}
        {button}
      </div>
      {screens && <LayerScreens drawing={screens} />}
      {diagrams.length > 0 && <DiagramsView diagrams={diagrams} />}
    </>
  );
}
