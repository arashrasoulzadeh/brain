package execution

import "encoding/json"

// FunctionProfile is fixed-size diagnostic metadata, not user output or proof
// of resource enforcement. All durations use local monotonic clocks.
type FunctionProfile struct {
	Warm                    bool  `json:"warm,omitempty"`
	WarmPoolWaitNanos       int64 `json:"warm_pool_wait_ns,omitempty"`
	CortexMeasured          bool  `json:"cortex_measured,omitempty"`
	CortexWaitNanos         int64 `json:"cortex_wait_ns,omitempty"`
	CortexAssignmentNanos   int64 `json:"cortex_assignment_ns,omitempty"`
	LauncherNanos           int64 `json:"launcher_ns,omitempty"`
	ArtifactValidationNanos int64 `json:"artifact_validation_ns"`
	SandboxPreparationNanos int64 `json:"sandbox_preparation_ns"`
	ProcessSpawnNanos       int64 `json:"process_spawn_ns,omitempty"`
	RuntimeReadinessNanos   int64 `json:"runtime_readiness_ns,omitempty"`
	SandboxStartupNanos     int64 `json:"sandbox_startup_ns"`
	SandboxInvocationNanos  int64 `json:"sandbox_invocation_ns"`
	SandboxStopNanos        int64 `json:"sandbox_stop_ns"`
	FilesystemCleanupNanos  int64 `json:"filesystem_cleanup_ns"`
	ArtifactFetchNanos      int64 `json:"artifact_fetch_ns,omitempty"`
	BundleOpenNanos         int64 `json:"bundle_open_ns,omitempty"`
	NeuronDurationNanos     int64 `json:"neuron_duration_ns,omitempty"`
}

// AddFunctionProfile preserves the existing function envelope and its raw
// result. If metadata cannot be added, retain the original valid output.
func AddFunctionProfile(output json.RawMessage, profile FunctionProfile) json.RawMessage {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(output, &envelope) != nil || envelope == nil || envelope["result"] == nil {
		return output
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return output
	}
	envelope["profile"] = raw
	encoded, err := json.Marshal(envelope)
	if err != nil || len(encoded) > 1<<20 {
		return output
	}
	return encoded
}

// ReadFunctionProfile accepts only the fixed numeric schema, bounded to the
// invocation time scale. It never accepts arbitrary labels or text.
func ReadFunctionProfile(output json.RawMessage) (FunctionProfile, bool) {
	var envelope struct {
		Profile *FunctionProfile `json:"profile"`
	}
	if json.Unmarshal(output, &envelope) != nil || envelope.Profile == nil {
		return FunctionProfile{}, false
	}
	p := *envelope.Profile
	for _, v := range []int64{p.ArtifactValidationNanos, p.SandboxPreparationNanos, p.SandboxStartupNanos, p.ProcessSpawnNanos, p.RuntimeReadinessNanos, p.SandboxInvocationNanos, p.SandboxStopNanos, p.FilesystemCleanupNanos, p.ArtifactFetchNanos, p.BundleOpenNanos, p.NeuronDurationNanos, p.LauncherNanos, p.WarmPoolWaitNanos, p.CortexWaitNanos, p.CortexAssignmentNanos} {
		if v < 0 || v > 60_000_000_000 {
			return FunctionProfile{}, false
		}
	}
	return p, true
}

type FunctionStage struct {
	Name  string
	Nanos int64
}

// Stages is a fixed allowlist shared by execution logs and metrics.
func (p FunctionProfile) Stages() []FunctionStage {
	return []FunctionStage{
		{"artifact fetch", p.ArtifactFetchNanos},
		{"bundle verification", p.BundleOpenNanos},
		{"runtime artifact validation", p.ArtifactValidationNanos},
		{"sandbox preparation", p.SandboxPreparationNanos},
		{"sandbox startup", p.SandboxStartupNanos},
		{"sandbox invocation", p.SandboxInvocationNanos},
		{"sandbox termination", p.SandboxStopNanos},
		{"filesystem cleanup", p.FilesystemCleanupNanos},
	}
}

// FunctionRuntimeStages reads optional trusted-worker timing measurements.
// Missing or invalid fields are omitted, not treated as zero observations.
// Stage names and ordering are fixed for bounded metrics cardinality.
func FunctionRuntimeStages(output json.RawMessage) []FunctionStage {
	var envelope struct {
		Timings struct {
			NodeEntry  *float64 `json:"node_entry_ms"`
			Descriptor *float64 `json:"descriptor_ms"`
			Source     *float64 `json:"source_ms"`
			Helper     *float64 `json:"helper_ms"`
			VMSetup    *float64 `json:"vm_setup_ms"`
		} `json:"timings"`
	}
	if json.Unmarshal(output, &envelope) != nil {
		return nil
	}
	t := envelope.Timings
	var stages []FunctionStage
	for _, v := range []struct {
		name string
		ms   *float64
	}{
		{"node initialization", t.NodeEntry},
		{"descriptor loading", t.Descriptor},
		{"source loading", t.Source},
		{"SDK helper loading", t.Helper},
		{"VM setup", t.VMSetup},
	} {
		if v.ms != nil && *v.ms >= 0 && *v.ms <= 60000 {
			stages = append(stages, FunctionStage{v.name, int64(*v.ms * 1e6)})
		}
	}
	return stages
}

// FunctionLauncherStages partitions readiness without attributing the
// unmeasured remainder specifically to Seatbelt. The marker is observed by
// the Go reader and can include scheduling and pipe delay.
func FunctionLauncherStages(p FunctionProfile, runtime []FunctionStage) []FunctionStage {
	if p.Warm || p.LauncherNanos <= 0 || p.LauncherNanos > p.RuntimeReadinessNanos {
		return nil
	}
	stages := []FunctionStage{{"launcher preparation", p.LauncherNanos}}
	var measured int64
	count := 0
	for _, s := range runtime {
		if s.Name == "VM setup" {
			continue
		}
		measured += s.Nanos
		count++
	}
	if count == 4 && p.LauncherNanos+measured <= p.RuntimeReadinessNanos {
		stages = append(stages, FunctionStage{"post-launcher readiness remainder", p.RuntimeReadinessNanos - p.LauncherNanos - measured})
	}
	return stages
}
