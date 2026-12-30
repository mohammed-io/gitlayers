import { fileStateKey, setFileCollapsed, useUi } from "../../store";
import { useProjectID } from "../../lib/query";
import { foldGroups } from "../../lib/test-file";
import { IconCode, IconFlask, IconFoldVertical, IconUnfoldVertical } from "../../ui/icons";
import type { LayerFile } from "../../types";
import { segment, segmentGroup } from "../../ui/kit";

/**
 * One segmented control for folding a layer's test files and its other files.
 * A lit half is open; a folded half goes dim and its arrows turn outward.
 */
export function FoldButtons({ files }: { files: LayerFile[] }) {
  const projectID = useProjectID() ?? "";
  const { collapsedFiles } = useUi();
  const groups = foldGroups(files, (path) => !!collapsedFiles[fileStateKey(projectID, path)]);
  return (
    <div role="group" aria-label="Fold files" className={`ml-auto ${segmentGroup}`}>
      {groups.map(({ name, paths, collapse }) => {
        const label = `${collapse ? "Collapse" : "Expand"} ${name}`;
        return (
          <button
            key={name}
            type="button"
            aria-label={label}
            title={label}
            onClick={() => paths.forEach((path) => setFileCollapsed(projectID, path, collapse))}
            className={segment(collapse)}
          >
            {name === "tests" ? (
              <span className={`flex ${collapse ? "text-[#cbb6ff]" : ""}`}>
                <IconFlask size={13} />
              </span>
            ) : (
              <IconCode size={13} />
            )}
            {name === "tests" ? "Tests" : "Code"}
            {collapse ? <IconFoldVertical size={13} /> : <IconUnfoldVertical size={13} />}
          </button>
        );
      })}
    </div>
  );
}
