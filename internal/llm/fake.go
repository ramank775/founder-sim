package llm

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"
)

// fakePeopleLine picks out the first name from the prompt's own PEOPLE
// section ("- Papa (father, disposition 0.7): ..."), so the fake model's
// default answer can include a message from a known NPC with a question and
// both branches (docs/GAME_SCREEN.md §12's "Fake model"), the way a Script'd
// test answer would have to spell out by hand otherwise. Anchored to the
// PEOPLE block specifically (not any "- foo (" line anywhere in the prompt,
// which the WHAT GOES WRONG and other sections also produce).
var fakePeopleLine = regexp.MustCompile(`(?ms)^PEOPLE\n- ([^(]+) \(`)

// Fake is a deterministic stand-in: it lets the whole loop run with no
// model at all (FOUNDER_SIM_FAKE_LLM=1) and drives tests. It answers
// classification and turns with plausible, valid JSON, and echoes the
// action so you can see the plumbing work.
type Fake struct {
	mu    sync.Mutex
	Calls []Request
	// Script, if non-empty, is returned in order instead of the defaults.
	Script []string
	// Delay, if set (FOUNDER_SIM_FAKE_LLM_DELAY), is slept before answering,
	// so a move's "busy" pacing (docs/GAME_SCREEN.md §3.4) can be seen in dev
	// without a real model. Zero value (the default in every test) answers
	// at once.
	Delay time.Duration
}

func (f *Fake) Complete(ctx context.Context, req Request) (Response, error) {
	if f.Delay > 0 {
		select {
		case <-time.After(f.Delay):
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, req)
	if len(f.Script) > 0 {
		s := f.Script[0]
		f.Script = f.Script[1:]
		return Response{Content: s, Model: "fake"}, nil
	}
	last := req.Messages[len(req.Messages)-1].Content
	switch {
	case strings.Contains(last, `"segment"`):
		return Response{Content: `{"segment":"b2b_saas","reason":"fake"}`, Model: "fake"}, nil
	default:
		action := last
		if i := strings.LastIndex(last, "Founder's action:"); i >= 0 {
			action = strings.TrimSpace(last[i+len("Founder's action:"):])
		}
		out := map[string]any{
			"narration": "You spend part of the day on: " + strings.TrimSpace(action) + ". (fake model)",
			"headline":  "Fake narrator responds",
			"kind":      "move",
			"minutes":   30,
			"outcomes": []map[string]any{
				{"weight": 0.6, "narration": "It goes roughly as planned.", "headline": "It goes as planned"},
				{"weight": 0.4, "narration": "It takes longer than you thought and someone calls mid-way.",
					"headline": "It takes longer than planned", "deltas": []map[string]any{}},
			},
			"todos":   []string{"Follow up on: " + strings.TrimSpace(action)},
			"pending": []map[string]any{{"in_days": 2, "description": "Someone gets back to you about: " + strings.TrimSpace(action), "probability": 0.7}},
		}
		if m := fakePeopleLine.FindStringSubmatch(last); m != nil {
			name := strings.TrimSpace(m[1])
			out["messages"] = []map[string]any{{
				"from": name, "channel": "whatsapp", "in_min": 60,
				"text": name + " gets back to you.", "question": "Sound good?",
				"accept":  []map[string]any{{"weight": 1, "narration": "They're glad."}},
				"decline": []map[string]any{{"weight": 1, "narration": "They shrug it off."}},
			}}
		}
		raw, _ := json.Marshal(out)
		return Response{Content: string(raw), Model: "fake"}, nil
	}
}
