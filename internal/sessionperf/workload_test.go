package sessionperf

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"switchboard/internal/native"
)

func TestFixture(t *testing.T) {
	for _, profile := range Profiles {
		t.Run(profile.Name, func(t *testing.T) {
			encoded := wireJSON(t, Build(profile))
			if !bytes.Equal(encoded, wireJSON(t, Build(profile))) {
				t.Fatal("fixture changed across generations")
			}
			var fixture Fixture
			if err := json.Unmarshal(encoded, &fixture); err != nil {
				t.Fatal(err)
			}
			missing := min(2_000, profile.Count*2/3)
			if fixture.Snapshot.Seq != int64(profile.Count) ||
				fixture.Initial.Seq != int64(profile.Count-missing) ||
				fixture.Final.Seq != int64(profile.Count+opsPerTurn) ||
				len(fixture.Ops) != missing || len(fixture.Live) != opsPerTurn {
				t.Fatalf("snapshot/initial/final seq = %d/%d/%d, ops/live = %d/%d",
					fixture.Snapshot.Seq, fixture.Initial.Seq, fixture.Final.Seq, len(fixture.Ops), len(fixture.Live))
			}
			if len(fixture.Snapshot.Items) != profile.Count/10 {
				t.Fatalf("snapshot items = %d, want %d", len(fixture.Snapshot.Items), profile.Count/10)
			}
			transcript := native.NewTranscript()
			transcript.Seq, transcript.State = fixture.Initial.Seq, fixture.Initial.State
			for _, item := range fixture.Initial.Items {
				transcript.Apply(native.Op{Op: "add", Item: item})
			}
			foldAndCheck := func(ops []native.Op, want native.Snapshot) {
				t.Helper()
				for _, op := range ops {
					if op.Seq != transcript.Seq+1 || op.Raw != 0 {
						t.Fatalf("unexpected op seq/raw %d/%d after %d", op.Seq, op.Raw, transcript.Seq)
					}
					transcript.Apply(op)
				}
				got := native.Snapshot{Seq: transcript.Seq, Items: transcript.List(), State: transcript.State}
				if !bytes.Equal(wireJSON(t, got), wireJSON(t, want)) {
					t.Fatalf("folded snapshot differs at seq %d", want.Seq)
				}
			}
			foldAndCheck(fixture.Ops, fixture.Snapshot)
			foldAndCheck(fixture.Live, fixture.Final)

			depths := map[string]int{}
			var nested, bigOutput bool
			for _, item := range fixture.Snapshot.Items {
				if parent := item.Str("parent"); parent != "" {
					depth, exists := depths[parent]
					if !exists {
						t.Fatalf("item %s appears before parent %s", item.ID(), parent)
					}
					depths[item.ID()] = depth + 1
					nested = nested || depth >= 1
				} else {
					depths[item.ID()] = 0
				}
				if output, ok := item["output"].(map[string]any); ok {
					out, _ := output["text"].(string)
					bigOutput = bigOutput || len(out) >= 16<<10
				}
				for key := range item {
					if strings.HasPrefix(key, "_") {
						t.Fatalf("fixture carries private field %s", key)
					}
				}
			}
			if !nested || !bigOutput {
				t.Fatalf("nested helper details = %v, large tool output = %v", nested, bigOutput)
			}
		})
	}
}

func wireJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
