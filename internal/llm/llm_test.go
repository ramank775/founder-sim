package llm

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/kb"
)

// TestFakeDelaySleepsAndRespectsCancellation: FOUNDER_SIM_FAKE_LLM_DELAY
// (docs/GAME_SCREEN.md build step "backend") makes the fuse-is-the-wait
// pacing visible in dev; a cancelled context must still return promptly.
func TestFakeDelaySleepsAndRespectsCancellation(t *testing.T) {
	f := &Fake{Delay: 30 * time.Millisecond}
	start := time.Now()
	if _, err := f.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if time.Since(start) < 30*time.Millisecond {
		t.Fatal("Fake.Delay did not sleep before answering")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Complete(ctx, Request{Messages: []Message{{Role: "user", Content: "hi"}}}); err == nil {
		t.Fatal("expected a cancelled context to abort the delay")
	}
}

func TestExtractJSON(t *testing.T) {
	cases := map[string]string{
		`{"a":1}`: `{"a":1}`,
		"Sure! Here you go:\n```json\n{\"a\":{\"b\":\"}\"}}\n```\nDone.": `{"a":{"b":"}"}}`,
		`prefix {"x":"esc\"aped"} suffix`:                                `{"x":"esc\"aped"}`,
	}
	for in, want := range cases {
		got, err := ExtractJSON(in)
		if err != nil || got != want {
			t.Errorf("ExtractJSON(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ExtractJSON("no json here"); err == nil {
		t.Error("expected error for no JSON")
	}
}

// TestConfigFromEnvModelOptionalForClaudeCode: FOUNDER_SIM_LLM_MODEL is
// required for an ordinary OpenAI-compatible server default, but claude-code://
// accepts no model the same way NewClaudeCode does, so a server default of
// bare "claude-code://" (relying on Claude Code's own default model) must
// not be rejected (finding).
func TestConfigFromEnvModelOptionalForClaudeCode(t *testing.T) {
	t.Setenv("FOUNDER_SIM_LLM_BASE_URL", "claude-code://")
	t.Setenv("FOUNDER_SIM_LLM_MODEL", "")
	t.Setenv("FOUNDER_SIM_LLM_API_KEY", "")
	if _, err := ConfigFromEnv(); err != nil {
		t.Fatalf("claude-code:// with no model should be accepted, got %v", err)
	}
}

// TestConfigFromEnvRequiresModelOtherwise: a non-claude-code base URL with
// no model set is a misconfiguration, not "nothing configured" — the
// caller (cmd/founder-sim's serve) relies on this error to fail loudly
// instead of silently dropping the server default (finding).
func TestConfigFromEnvRequiresModelOtherwise(t *testing.T) {
	t.Setenv("FOUNDER_SIM_LLM_BASE_URL", "https://litellm.internal:4000")
	t.Setenv("FOUNDER_SIM_LLM_MODEL", "")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("expected an error for a base URL with no model")
	}
}

func TestParseProposalRejectsGarbage(t *testing.T) {
	if _, err := ParseProposal(`{"todos":["x"]}`); err == nil {
		t.Fatal("proposal without narration or outcomes should fail")
	}
	p, err := ParseProposal(`{"narration":"ok","reasoning":"models add this","minutes":45}`)
	if err != nil || p.Minutes != 45 {
		t.Fatalf("unknown fields should be tolerated: %v", err)
	}
}

// TestPromptGivesTAndValidRelationVocabulary is the fix for two findings:
// "remind"'s at_min must be an absolute T, but the prompt gave only the
// weekday/clock-time derived from it, never T itself; and a model-introduced
// NPC's "relation" is checked against a fixed vocabulary (from content) that
// the prompt never showed the model, so most model-introduced people could
// never actually message the founder.
func TestPromptGivesTAndValidRelationVocabulary(t *testing.T) {
	base, err := kb.Load("../../content")
	if err != nil {
		t.Fatal(err)
	}
	f := &Fake{}
	n := &Narrator{C: f, KB: base}
	run := engine.NewRun("t", 1, 0, engine.Player{Idea: "x", Segment: engine.SegmentB2BSaaS})
	run.Risks = base.RisksFor(run.Player.Segment)
	run.Content = base.InboxContent()
	move := run.BeginMove(run.CurrentMin, 0)

	if _, _, err := n.Turn(context.Background(), TurnInput{Run: run, Action: "call the landlord", Move: move}); err != nil {
		t.Fatal(err)
	}
	prompt := f.Calls[0].Messages[1].Content
	if !strings.Contains(prompt, fmt.Sprintf("T=%d minutes since day 0's 6am", move.StartMin)) {
		t.Errorf("prompt should print T itself, so a reminder's at_min has something to be computed against; got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "must be exactly one of:") || !strings.Contains(prompt, "parent") || !strings.Contains(prompt, "landlord") {
		t.Errorf("prompt should give the model the valid relation vocabulary for a new person; got:\n%s", prompt)
	}
}

func TestTurnRetriesOnceThenApplies(t *testing.T) {
	base, err := kb.Load("../../content")
	if err != nil {
		t.Fatal(err)
	}
	f := &Fake{Script: []string{"this is not json", `{"narration":"Second try.","minutes":90,"deltas":[{"op":"money_add","amount":-1000}]}`}}
	n := &Narrator{C: f, KB: base}
	run := engine.NewRun("t", 1, 0, engine.Player{Idea: "x", Savings: 5000, Segment: engine.SegmentB2BSaaS})
	run.Risks = base.RisksFor(run.Player.Segment)
	move := run.BeginMove(run.CurrentMin, 0)

	p, _, err := n.Turn(context.Background(), TurnInput{Run: run, Action: "email three agencies for quotes", Move: move})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Calls) != 2 {
		t.Fatalf("expected one retry, got %d calls", len(f.Calls))
	}
	if !strings.Contains(f.Calls[1].Messages[len(f.Calls[1].Messages)-1].Content, "not valid") {
		t.Fatal("retry did not carry the error back to the model")
	}
	// Prompt carries the hidden checklist and facts, and the action.
	prompt := f.Calls[0].Messages[1].Content
	for _, want := range []string{"TIME:", "BODY:", "HIDDEN CHECKLIST", "pg_needs_company", "imaginary wall", "FACTS", "Founder's action: email three agencies"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	p.M, p.S, p.GiveMin, p.StartMin = move.M, move.S, move.GiveMin, move.StartMin
	res := run.Apply(p, engine.Source{Kind: "llm"})
	if res.Minutes != 90 || run.World.Money != 4000 || res.Narration != "Second try." {
		t.Fatalf("apply result wrong: %+v money=%d", res, run.World.Money)
	}
}

// TestFakeEmitsKindAndMinutes: the fake model must speak the current wire
// shape (kind/minutes), not the retired slot_cost, so tests that drive it
// exercise the real move-cost path (docs/GAME_SCREEN.md §12, §14).
func TestFakeEmitsKindAndMinutes(t *testing.T) {
	f := &Fake{}
	resp, err := f.Complete(context.Background(), Request{Messages: []Message{
		{Role: "user", Content: "Founder's action: call a vendor"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseProposal(resp.Content)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != "move" || p.Minutes != 30 {
		t.Fatalf("fake proposal = %+v, want kind=move minutes=30", p)
	}
}

func TestClassifyWithFake(t *testing.T) {
	n := &Narrator{C: &Fake{}}
	seg, err := n.Classify(context.Background(), "invoicing for freelancers", "backend dev")
	if err != nil || seg != engine.SegmentB2BSaaS {
		t.Fatalf("classify = %q, %v", seg, err)
	}
}
