package cortex

import "brain/internal/execution"

// Fixed buckets and stage names keep memory and metric cardinality bounded.
// Histograms count successful profiled assignments during this Brain lifetime.
var functionStageBuckets = [...]int64{100000, 500000, 1000000, 5000000, 10000000, 25000000, 50000000, 100000000, 250000000, 500000000, 1000000000, 2500000000, 5000000000, 15000000000, 60000000000}

type FunctionStageHistogram struct {
	Name       string
	Count      uint64
	SumSeconds float64
	Buckets    [len(functionStageBuckets)]uint64
}

type FunctionStageHistograms [22]FunctionStageHistogram

func (h *FunctionStageHistograms) observe(p execution.FunctionProfile, runtimeStages []execution.FunctionStage) {
	stages := append(p.Stages(), execution.FunctionStage{Name: "process spawn", Nanos: p.ProcessSpawnNanos}, execution.FunctionStage{Name: "runtime readiness", Nanos: p.RuntimeReadinessNanos})
	stages = append(stages, execution.FunctionLauncherStages(p, runtimeStages)...)
	stages = append(stages, runtimeStages...)
	if p.WarmPoolWaitNanos > 0 {
		stages = append(stages, execution.FunctionStage{Name: "warm pool lookup and wait", Nanos: p.WarmPoolWaitNanos})
	}
	if p.CortexMeasured {
		stages = append(stages, execution.FunctionStage{Name: "cortex queue wait", Nanos: p.CortexWaitNanos}, execution.FunctionStage{Name: "cortex assignment", Nanos: p.CortexAssignmentNanos})
	}
	if p.NeuronDurationNanos > 0 {
		name := "cold neuron execution"
		if p.Warm {
			name = "warm neuron execution"
		}
		stages = append(stages, execution.FunctionStage{Name: name, Nanos: p.NeuronDurationNanos})
	}
	for _, stage := range stages {
		if p.Warm && (stage.Name == "sandbox startup" || stage.Name == "process spawn" || stage.Name == "runtime readiness" || stage.Name == "node initialization" || stage.Name == "descriptor loading" || stage.Name == "source loading" || stage.Name == "SDK helper loading") {
			continue
		}
		var v *FunctionStageHistogram
		for i := range h {
			if h[i].Name == stage.Name || h[i].Name == "" {
				v = &h[i]
				break
			}
		}
		if v == nil {
			continue
		}
		v.Name = stage.Name
		v.Count++
		v.SumSeconds += float64(stage.Nanos) / 1e9
		for j, bound := range functionStageBuckets {
			if stage.Nanos <= bound {
				v.Buckets[j]++
			}
		}
	}
}

// FunctionStageBucketSeconds returns a copy, not mutable global state.
func FunctionStageBucketSeconds() []float64 {
	out := make([]float64, len(functionStageBuckets))
	for i, nanos := range functionStageBuckets {
		out[i] = float64(nanos) / 1e9
	}
	return out
}
