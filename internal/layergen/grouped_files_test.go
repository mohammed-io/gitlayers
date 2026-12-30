package layergen

import "testing"

func TestLayersNamedWithoutFilesAreRejected(t *testing.T) {
	full := GroupingLayer{Files: []GroupingFile{{ID: "file-1"}}}
	if !mostLayersEmpty(GroupingOutput{Layers: []GroupingLayer{full, {}, {}}}) {
		t.Fatal("titles without files must not pass as a grouping")
	}
	if mostLayersEmpty(GroupingOutput{Layers: []GroupingLayer{full, full, {}}}) {
		t.Fatal("one empty layer is tolerated; omissions are backfilled")
	}
}
