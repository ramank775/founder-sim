package llm

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/ramank775/founder-sim/engine"
)

func longRun() *engine.Run {
	r := engine.NewRun("t", 1, 0, engine.Player{Idea: "x", Segment: engine.SegmentB2BSaaS})
	r.NPCs = []engine.NPC{{ID: "npc.agency", Name: "Rohan from BrightBuild", Relation: "agency"}}
	r.Log = append(r.Log, engine.LogEntry{Day: 2, Kind: "narration",
		Text: "Rohan from BrightBuild promises the MVP in three weeks, no more."})
	for day := 3; day <= 19; day++ {
		r.Log = append(r.Log, engine.LogEntry{Day: day, Kind: "narration",
			Text: fmt.Sprintf("Day %d passes with nothing notable.", day)})
	}
	r.CurrentDay = 20
	return r
}

// TestEarlierMemoryRecallsNamedNPC: a day-2 promise from a named NPC is
// still recalled on day 20, once that turn's action names them again, even
// though the log is 18 entries deep and the promise long fell out of the
// 4-entry RECENT NARRATION window.
func TestEarlierMemoryRecallsNamedNPC(t *testing.T) {
	r := longRun()
	got := earlierMemory(r, "check in with Rohan from BrightBuild about the build")
	joined := strings.Join(got, " | ")
	if !strings.Contains(joined, "three weeks") {
		t.Fatalf("expected the day-2 promise recalled on day 20, got: %v", got)
	}
	if !strings.HasPrefix(got[len(got)-1], "day 2:") && !strings.Contains(joined, "day 2:") {
		t.Fatalf("expected the recalled line tagged day 2, got: %v", got)
	}
}

// TestEarlierMemorySkipsUnrelatedTurns: an action that names nobody and
// shares no words with the log should not drag old lines back in.
func TestEarlierMemorySkipsUnrelatedTurns(t *testing.T) {
	r := longRun()
	got := earlierMemory(r, "buy stationery for the office")
	for _, line := range got {
		if strings.Contains(line, "Rohan") || strings.Contains(line, "three weeks") {
			t.Fatalf("unrelated action should not recall Rohan's promise, got: %v", got)
		}
	}
}

// TestEarlierMemoryCapsAndOrders: at most 5 lines, oldest first.
func TestEarlierMemoryCapsAndOrders(t *testing.T) {
	r := engine.NewRun("t", 1, 0, engine.Player{Idea: "x", Segment: engine.SegmentB2BSaaS})
	for day := 1; day <= 20; day++ {
		r.Log = append(r.Log, engine.LogEntry{Day: day, Kind: "narration",
			Text: fmt.Sprintf("Day %d: the GST registration paperwork sits untouched.", day)})
	}
	got := earlierMemory(r, "check on the GST registration paperwork")
	if len(got) != 5 {
		t.Fatalf("expected 5 lines (capped), got %d: %v", len(got), got)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1] >= got[i] {
			t.Fatalf("expected oldest-first order, got: %v", got)
		}
	}
}

// TestEarlierMemoryIsDeterministic: same run, same query, same result.
func TestEarlierMemoryIsDeterministic(t *testing.T) {
	r := longRun()
	first := earlierMemory(r, "check in with Rohan from BrightBuild")
	for i := 0; i < 5; i++ {
		if got := earlierMemory(r, "check in with Rohan from BrightBuild"); !reflect.DeepEqual(first, got) {
			t.Fatalf("run %d differed: %v vs %v", i, got, first)
		}
	}
}
