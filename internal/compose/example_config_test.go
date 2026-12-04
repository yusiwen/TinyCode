package compose

import (
	"testing"

	"github.com/yusiwen/tinycode/agent"
	"github.com/yusiwen/tinycode/config"
)

// TestTheExampleConfigDeclaresTheRecordingDefaults keeps the shipped example and
// the code's defaults from drifting apart, and ties the config layer's numbers to
// the agent package's fallbacks: a store bounded at 200 runs by the example and
// at 64 MiB by the code would bound neither.
func TestTheExampleConfigDeclaresTheRecordingDefaults(t *testing.T) {
	// Through the real loader, not a raw decode: the example carries $comment
	// notes that only the loader strips, and the loader is what a user's run
	// actually uses.
	example := loadShippedExampleConfig(t)
	spec := example.TrajectorySpec()
	if !spec.Enabled {
		t.Fatal("the example switches recording off")
	}
	if spec.Capture != config.TrajectoryCaptureMetadata {
		t.Fatalf("the example's capture = %q, want metadata", spec.Capture)
	}
	if spec.MaxRuns != agent.TrajectoryMaxRuns || spec.MaxBytes != agent.TrajectoryMaxBytes {
		t.Fatalf("the example bounds are %d / %d, the agent's fallbacks are %d / %d",
			spec.MaxRuns, spec.MaxBytes, agent.TrajectoryMaxRuns, agent.TrajectoryMaxBytes)
	}
	if spec.MaxRuns != config.DefaultTrajectoryMaxRuns || spec.MaxBytes != config.DefaultTrajectoryMaxBytes {
		t.Fatalf("the example bounds differ from the config defaults")
	}
}
