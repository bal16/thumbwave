package transport_test

import (
	"testing"

	"github.com/bal16/thumbwave/host/internal/transport"
)

type replayVectors struct {
	WindowSize uint64 `json:"window_size"`
	Cases      []struct {
		Name  string `json:"name"`
		Steps []struct {
			Op      string `json:"op"`
			Counter uint64 `json:"counter"`
			Want    bool   `json:"want"`
		} `json:"steps"`
	} `json:"cases"`
}

func TestReplayWindowFromVectors(t *testing.T) {
	v := loadJSON[replayVectors](t, "replay_vectors.json")
	if v.WindowSize != transport.ReplayWindowSize {
		t.Fatalf("vector window_size=%d, want %d", v.WindowSize, transport.ReplayWindowSize)
	}

	for _, tc := range v.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var w transport.ReplayWindow
			for i, step := range tc.Steps {
				var got bool
				switch step.Op {
				case "check":
					got = w.Check(step.Counter)
				case "accept":
					got = w.Accept(step.Counter)
				default:
					t.Fatalf("step %d: unknown op %q", i, step.Op)
				}
				if got != step.Want {
					t.Fatalf("step %d (%s counter=%d): got %v, want %v", i, step.Op, step.Counter, got, step.Want)
				}
			}
		})
	}
}
