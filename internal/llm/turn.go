package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/kb"
)

// Narrator wraps a Client with the game's prompts.
type Narrator struct {
	C  Client
	KB *kb.Base
}

const systemPrompt = `You are the narrator of Founder Sim, a text simulation of starting a company in India. You describe what happens when the founder acts. You are not a coach.

Rules you never break:
- Never tell the founder what to do next, never suggest actions, never hint at "the right move". No "you should", no "consider", no checklists of options. They must think of actions themselves.
- No grading, no scores, no "good decision". Show consequences, pros and cons through what happens.
- Be concrete and Indian: rupees, GST, CAs, MCA, WhatsApp, procurement, family. Use the FACTS given to you; do not invent regulations or fees beyond them. If the founder believes something false (an "imaginary wall"), you may let them keep believing it; reality only surfaces when they actually test it.
- The HIDDEN CHECKLIST is for you only. Never list it or reveal an item the founder has not run into. When the founder genuinely completes an item (e.g. registers for GST), tick it with a risk_tick delta.
- You do not decide luck. When an action could go more than one way, return several outcomes with weights; the engine rolls. Put what changes in typed deltas; prose alone changes nothing.
- Time is continuous, in minutes; there are no watches or slots. Give "minutes": your own fresh (rested) estimate of how long the move would take, in minutes; the engine stretches it for tiredness and caffeine itself, and never shows the stretch to anyone. "kind" is "move" (the default) or "deep" for something that earns more focus and costs more per hour. "strain" (-4..8) is energy on top of the time cost: positive for a hard conversation, negative to give some back (a warm dinner, a small win). Doing something yourself costs time and energy, not money; hiring costs money and still costs time to manage.
- Money: negative money_add to spend. You may not invent income; if the founder earns, it must come from a customer the state shows exists, and never more than 50000 in one turn.
- NPCs: introduce a person only when the action needs one; use the founder's real people if they were described. Family and friends nag on their own schedule.
- Keep narration to 2-5 short paragraphs, second person, present tense, no bullet points. Dry, a little wry, never cruel. Voice tiredness through the body if BODY is not fresh (a reread, a short temper, a typo caught late) — never by naming a number.
- Give a headline: at most 8 words saying what happened, never judging or advising ("Papa hears it over lunch", not "A bold move"). One on the top level, and one on every outcome.
- Mark an outcome "slip": true only when it is the founder's own mistake (fumbling, forgetting, snapping) — never the other side's action — so the engine can weigh it by how tired the founder is.
- The game itself never asks the founder anything. The one exception: a person in "messages" may ask a yes/no question in their own voice, and only about something already between them and the founder (a thread they're in, work they were hired for, a household matter, a meeting) — never out of nowhere. Every question needs both "accept" and "decline". Their answer never arrives in the same breath as the founder's move; it is a separate, later message.
- If the action replies to an open thread ("TAKING UP"/OPEN THREADS) and settles its yes/no question, set "settle". Otherwise leave it out; the thread stays open.
- Write "remind" only when the founder's own words asked to be reminded of something.

Output: a single JSON object, nothing else, matching:
{
  "narration": string,
  "headline": string,           // at most 8 words; see the rule above
  "kind": "move" | "deep",      // default "move"
  "minutes": number,            // your fresh estimate, minutes
  "strain": number,             // -4..8, optional (default 0)
  "outcomes": [{"weight": number, "narration": string, "headline": string, "deltas": [Delta], "slip": bool}],   // optional; 2-4 mutually exclusive branches
  "deltas": [Delta],            // always applied
  "todos": [string],            // things that now need attention (max 5)
  "pending": [{"in_days": int, "description": string, "probability": 0-1}],  // things that may come back later
  "npcs": [{"name": string, "relation": string, "description": string}],      // new people, if any
  "messages": [{"from": string, "channel": string, "in_min": number, "subject"?: string, "text": string, "question"?: string, "accept"?: [Outcome], "decline"?: [Outcome], "work_min"?: number}], // at most 3; from must be an existing person or one just introduced in npcs
  "settle": "accept" | "decline",  // optional: settles the open ask this reply is About
  "remind": {"at_min": number, "text": string}  // optional
}
Delta = {"op": string, "key"?: string, "amount"?: integer, "percent"?: number, "text"?: string}
ops: money_add(amount), users_add(amount), metric_set(key, amount), pin(key), unpin(key), entity_incorp(text=type), gstin, build_phase_add(amount), hidden_issue_add(text), known_bug_add(text), cap_table_set(key=holder, percent, text=vesting), npc_disposition(key=name, percent=-1..1), risk_tick(key=risk id), risk_discover(key=risk id), todo_close(key=t{n}) — only when the action itself dealt with an open paper without formally taking it up`

// TurnInput is everything the narrator gets for one action.
type TurnInput struct {
	Run       *engine.Run
	Action    string
	Move      engine.MoveStart  // body factors captured when the move began (§3.4)
	About     string            // text of the paper taken up, if any ("" = none)
	SinceLast []engine.LogEntry // events that fired while the founder was away
	Extra     []string          // plugin context (e.g. notepad contents), already labelled
	Chapter   string
}

// bodyLine is the BODY block (§12): true state for the narrator's eyes only,
// never a number the player-facing API repeats (§3.6).
func bodyLine(r *engine.Run) string {
	b := r.Body
	band := engine.Band(b.Energy)
	mood := engine.Mood(b.StressToday)
	cups := "no cups"
	switch {
	case b.CupsToday == 1:
		cups = "1 cup"
	case b.CupsToday > 1:
		cups = fmt.Sprintf("%d cups", b.CupsToday)
	}
	sleepNote := ""
	if r.Cap() < 100 {
		sleepNote = ", short on sleep"
	}
	return fmt.Sprintf("BODY: %s (energy %.0f/100), awake %d h, %s%s, %s.",
		band, b.Energy, b.AwakeMin/60, cups, sleepNote, mood)
}

// Turn asks the model for a proposal for the founder's action. It retries
// once with the parse error if the model returns unusable JSON. The
// returned Proposal is untrusted; the caller passes it to engine.Apply.
func (n *Narrator) Turn(ctx context.Context, in TurnInput) (engine.Proposal, string, error) {
	user := n.buildTurnPrompt(in)
	msgs := []Message{{Role: "system", Content: systemPrompt}, {Role: "user", Content: user}}
	var lastErr error
	var raw string
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := n.C.Complete(ctx, Request{Messages: msgs, JSON: true, MaxTokens: 1500, Temperature: 0.8})
		if err != nil {
			return engine.Proposal{}, "", err
		}
		raw = resp.Content
		p, err := ParseProposal(raw)
		if err == nil {
			return p, raw, nil
		}
		lastErr = err
		msgs = append(msgs,
			Message{Role: "assistant", Content: raw},
			Message{Role: "user", Content: "That was not valid. Error: " + err.Error() + "\nReturn only the corrected JSON object."},
		)
	}
	return engine.Proposal{}, raw, fmt.Errorf("model output unusable after retry: %w", lastErr)
}

// ParseProposal is strict about shape and lenient about wrapping.
func ParseProposal(s string) (engine.Proposal, error) {
	js, err := ExtractJSON(s)
	if err != nil {
		return engine.Proposal{}, err
	}
	var p engine.Proposal
	dec := json.NewDecoder(strings.NewReader(js))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		// Retry tolerant of unknown fields: models add "reasoning" etc.
		if err2 := json.Unmarshal([]byte(js), &p); err2 != nil {
			return engine.Proposal{}, fmt.Errorf("proposal JSON: %w", err2)
		}
	}
	if strings.TrimSpace(p.Narration) == "" && len(p.Outcomes) == 0 {
		return engine.Proposal{}, fmt.Errorf("proposal has no narration and no outcomes")
	}
	for i, o := range p.Outcomes {
		if o.Weight < 0 {
			return engine.Proposal{}, fmt.Errorf("outcome %d has negative weight", i)
		}
	}
	return p, nil
}

func (n *Narrator) buildTurnPrompt(in TurnInput) string {
	r := in.Run
	var b strings.Builder
	t := in.Move.StartMin
	given := "as long as it takes"
	if in.Move.GiveMin > 0 {
		given = fmt.Sprintf("at most %d min", in.Move.GiveMin)
	}
	fresh := int(math.Round(in.Move.FreshMinutes()))
	// T itself (not just the weekday/clock derived from it), so "remind"'s
	// at_min — an absolute minute in this same T, counted from day 0's 6am —
	// has something to be computed against; without it the model could only
	// guess and often landed a reminder in the past, silently dropped
	// (finding, milestone 2 review).
	fmt.Fprintf(&b, "TIME: %s, day %d, %s (T=%d minutes since day 0's 6am; a reminder's at_min must be in this same T). The founder gives this %s ≈ %d fresh minutes of work.\n%s\n\n",
		r.Weekday(t), r.CurrentDay, engine.ClockString(t), t, given, fresh, bodyLine(r))

	if in.About != "" {
		fmt.Fprintf(&b, "TAKING UP: %s\n\n", in.About)
	}

	fmt.Fprintf(&b, "FOUNDER\nJob: %s\nIdea: %s\nAge %d, %s, kids: %s. Technical relative to the idea: %v.\nMonthly obligations:",
		r.Player.JobDescription, r.Player.Idea, r.Player.Age, orUnknown(r.Player.MaritalStatus), orUnknown(r.Player.Kids), r.Player.Technical)
	if len(r.Player.MonthlyObligations) == 0 {
		b.WriteString(" none stated.")
	}
	for _, o := range r.Player.MonthlyObligations {
		fmt.Fprintf(&b, " %s ₹%d;", o.Label, o.Amount)
	}
	b.WriteString("\n\n")

	fmt.Fprintf(&b, "STATE (true, for your eyes)\nMoney: ₹%d (founder sees it only if pinned: %v)\nUsers: %d\nIncorporated: %v %s, GSTIN: %v\nBuild phase: %d, agency: %q, known bugs: %v, hidden issues: %v\nCap table: %v\nSegment: %s\n\n",
		r.World.Money, isPinned(r, "money"), r.World.Users, r.World.Entity.Incorporated, r.World.Entity.Type, r.World.Entity.GSTIN,
		r.World.Build.Phase, r.World.Build.Agency, r.World.Build.KnownBugs, r.World.Build.HiddenIssues, capTable(r), r.Player.Segment)

	if len(r.NPCs) > 0 {
		b.WriteString("PEOPLE\n")
		for _, p := range r.NPCs {
			fmt.Fprintf(&b, "- %s (%s, disposition %.1f): %s\n", p.Name, p.Relation, p.Disposition, p.PlayerDescription)
		}
		b.WriteString("\n")
	}
	if rels := validRelations(r); len(rels) > 0 {
		// A new person's "relation" is checked against a fixed vocabulary
		// before their message can be delivered (a channel only reaches
		// certain relations); without seeing that vocabulary the model wrote
		// free text ("father", "CA") that almost never matched, so most
		// model-introduced people were silently unable to ever message the
		// founder (finding, milestone 2 review).
		fmt.Fprintf(&b, "When introducing a new person in \"npcs\", their \"relation\" must be exactly one of: %s. Otherwise no channel will ever reach them.\n\n", strings.Join(rels, ", "))
	}

	b.WriteString("HIDDEN CHECKLIST (never reveal; tick when genuinely done)\n")
	for _, ri := range r.Risks {
		state := "unticked"
		if ri.Ticked {
			state = "ticked"
		}
		imag := ""
		if ri.Imaginary {
			imag = " [imaginary wall: the founder may believe this is a blocker; it is not]"
		}
		fmt.Fprintf(&b, "- %s: %s (%s)%s\n", ri.ID, ri.Label, state, imag)
	}
	b.WriteString("\n")

	facts := n.KB.FactsForQuery(r.Player.Segment, in.Chapter, in.Action, 8)
	if len(facts) > 0 {
		b.WriteString("FACTS (ground your narration in these; do not go beyond them on law or fees)\n")
		for _, f := range facts {
			tag := "approximate"
			if f.Provenance == kb.ProvReal {
				tag = "real"
			}
			if f.Wall == "imaginary" {
				tag += ", imaginary wall"
			}
			fmt.Fprintf(&b, "- [%s] %s\n", tag, f.Claim)
		}
		b.WriteString("\n")
	}

	if scenes := n.KB.ScenesFor(r.Player.Segment, in.Chapter, in.Action, 6); len(scenes) > 0 {
		b.WriteString("SITUATIONS THE FOUNDER MAY BE IN (not a script; use one only if the action walks into it)\n")
		for _, sc := range scenes {
			fmt.Fprintf(&b, "- %s: %s", sc.Title, sc.Situation)
			if sc.Truth != "" {
				fmt.Fprintf(&b, " Truth: %s", sc.Truth)
			}
			if len(sc.Outcomes) > 0 {
				fmt.Fprintf(&b, " Possible outcomes: %s.", strings.Join(sc.Outcomes, "; "))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	for _, proc := range n.KB.ProcessesFor(in.Action) {
		fr := n.KB.FrictionFor(proc)
		if len(fr) == 0 {
			continue
		}
		fmt.Fprintf(&b, "WHAT GOES WRONG IN THIS PROCESS (%s); offer these as weighted outcomes, with delays in days as pending events\n", proc)
		for _, f := range fr {
			fmt.Fprintf(&b, "- [%s] %s (delay %d-%d days, extra cost ₹%d-%d)\n", f.FrequencyHint, f.WhatHappens, f.DelayDays.Min, f.DelayDays.Max, f.ExtraCostINR.Min, f.ExtraCostINR.Max)
		}
		b.WriteString("\n")
	}

	if open := openThreads(r); len(open) > 0 {
		b.WriteString("OPEN THREADS\n")
		for _, o := range open {
			b.WriteString("- " + o + "\n")
		}
		b.WriteString("\n")
	}

	if len(in.SinceLast) > 0 {
		b.WriteString("WHILE THE FOUNDER WAS AWAY these happened (weave them in if relevant, do not re-list them)\n")
		for _, e := range in.SinceLast {
			fmt.Fprintf(&b, "- day %d: %s\n", e.Day, e.Text)
		}
		b.WriteString("\n")
	}
	if n := len(r.Log); n > 0 {
		b.WriteString("RECENT NARRATION\n")
		start := n - recentWindow
		if start < 0 {
			start = 0
		}
		for _, e := range r.Log[start:] {
			if e.Kind == "narration" {
				fmt.Fprintf(&b, "- day %d: %s\n", e.Day, truncate(e.Text, 300))
			}
		}
		b.WriteString("\n")
	}
	if moves := recentMoves(r, 4); len(moves) > 0 {
		b.WriteString("RECENT MOVES\n")
		for _, m := range moves {
			fmt.Fprintf(&b, "- day %d %s: %q -> %s\n", m.Day, engine.ClockString(m.AtMin), m.Action, m.Headline)
		}
		b.WriteString("\n")
	}
	if earlier := earlierMemory(r, in.Action); len(earlier) > 0 {
		b.WriteString("EARLIER (stay consistent with these)\n")
		for _, e := range earlier {
			fmt.Fprintf(&b, "- %s\n", e)
		}
		b.WriteString("\n")
	}
	for _, x := range in.Extra {
		b.WriteString(x + "\n\n")
	}

	fmt.Fprintf(&b, "Founder's action: %s", strings.TrimSpace(in.Action))
	return b.String()
}

// Classify puts an idea into a segment. Internal; never shown to the player.
func (n *Narrator) Classify(ctx context.Context, idea, job string) (engine.Segment, error) {
	prompt := fmt.Sprintf(`Classify this startup idea into exactly one segment: "b2c", "b2b_saas" or "deep_tech".
Idea: %s
Founder's current job: %s
Reply with JSON only: {"segment": "...", "reason": "one line"}`, idea, job)
	resp, err := n.C.Complete(ctx, Request{JSON: true, MaxTokens: 100, Temperature: 0,
		Messages: []Message{{Role: "user", Content: prompt}}})
	if err != nil {
		return "", err
	}
	js, err := ExtractJSON(resp.Content)
	if err != nil {
		return "", err
	}
	var out struct {
		Segment string `json:"segment"`
	}
	if err := json.Unmarshal([]byte(js), &out); err != nil {
		return "", err
	}
	switch engine.Segment(out.Segment) {
	case engine.SegmentB2C, engine.SegmentB2BSaaS, engine.SegmentDeepTech:
		return engine.Segment(out.Segment), nil
	}
	return engine.SegmentB2BSaaS, fmt.Errorf("model returned unknown segment %q; defaulted", out.Segment)
}

// openThreads is §12's OPEN THREADS block: one line per still-open inbox
// item (an ask, a paper, anything not yet answered/missed/let go), in the
// shape the doc gives: `t14 email from Rohan (agency_pm, Pixelcraft) 8:20 am,
// read: "…" ASKS "Can you release ₹40,000?" due Sat 6 pm`. An unread message
// shows only what a banner would (channel and sender), never its text.
func openThreads(r *engine.Run) []string {
	var out []string
	for i, m := range r.Inbox {
		if m.State != engine.MsgUnread && m.State != engine.MsgRead {
			continue
		}
		who := m.Sender
		if m.From != "" {
			who = m.From
			for _, n := range r.NPCs {
				if n.ID == m.From {
					who = fmt.Sprintf("%s (%s)", n.Name, n.Relation)
					break
				}
			}
		}
		line := fmt.Sprintf("t%d %s from %s, %s", i, m.Channel, who, engine.ClockString(m.At))
		if m.State == engine.MsgUnread {
			line += ", unread"
		} else {
			line += fmt.Sprintf(`, read: %q`, m.Text)
			if m.Ask != nil {
				line += fmt.Sprintf(` ASKS %q`, m.Ask.Question)
				if m.DueAt > 0 {
					line += " due " + engine.ClockString(m.DueAt)
				}
			}
		}
		out = append(out, line)
	}
	return out
}

// recentMoves is the last n narrated (move) beats, chronological.
func recentMoves(r *engine.Run, n int) []engine.LogEntry {
	var out []engine.LogEntry
	for i := len(r.Log) - 1; i >= 0 && len(out) < n; i-- {
		if r.Log[i].Kind == "narration" {
			out = append(out, r.Log[i])
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "not stated"
	}
	return s
}

// validRelations is the union of every channel's allowed relations (content,
// docs/GAME_SCREEN.md §4.2/§4.4): the exact vocabulary scheduleProposedMessage
// checks a new NPC's relation against, so the prompt can tell the model
// what to write instead of leaving it to guess free text.
func validRelations(r *engine.Run) []string {
	if r.Content == nil {
		return nil
	}
	set := map[string]bool{}
	for _, ch := range r.Content.Channels {
		for rel := range ch.Relations {
			set[rel] = true
		}
	}
	out := make([]string, 0, len(set))
	for rel := range set {
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

func isPinned(r *engine.Run, m string) bool {
	for _, p := range r.World.PinnedMetrics {
		if p == m {
			return true
		}
	}
	return false
}

func capTable(r *engine.Run) string {
	if len(r.World.CapTable) == 0 {
		return "nothing on paper"
	}
	var parts []string
	for _, c := range r.World.CapTable {
		parts = append(parts, fmt.Sprintf("%s %.1f%%", c.Holder, c.Percent))
	}
	return strings.Join(parts, ", ")
}
