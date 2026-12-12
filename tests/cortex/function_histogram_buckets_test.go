package cortex_test

import (
	"slices"
	"testing"

	"brain/internal/cortex"
)

func TestFunctionStageBucketSecondsContract(t *testing.T) {
	want := []float64{0.0001, 0.0005, 0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 15, 60}
	got := cortex.FunctionStageBucketSeconds()
	if !slices.Equal(got, want) {
		t.Fatalf("stage histogram bucket seconds = %v, want %v", got, want)
	}
	if len(got) != len((cortex.FunctionStageHistogram{}).Buckets) {
		t.Fatal("bucket boundaries do not match histogram counter inventory")
	}
	got[0] = 999
	if fresh := cortex.FunctionStageBucketSeconds(); !slices.Equal(fresh, want) {
		t.Fatalf("caller mutated global bucket boundaries: %v", fresh)
	}
}
