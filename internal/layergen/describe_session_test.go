package layergen

import "testing"

func TestQuestionsUseTheSummariesHarness(t *testing.T) {
	// Chosen per step in settings, with no shared --bin.
	got := Options{DescribeBin: "claude", DescribeModel: "haiku"}.DescribeSession()
	if got.Bin != "claude" || got.Model != "haiku" {
		t.Fatalf("session = %+v, want the summaries harness", got)
	}
	if (Options{}).DescribeSession().Bin == "" {
		t.Fatal("with nothing chosen the default harness applies, as it does for passes")
	}
}
