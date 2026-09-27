package engine

import (
	"fmt"
	"strings"
	"testing"
)

// ---------- fixtures (docs/GAME_SCREEN.md §14 milestone 2) ----------

// inboxTestRun is a fresh run with no obligations (so the-1st's SMS never
// interferes with an inbox count a test is asserting) and inboxContent
// wired in.
func inboxTestRun(content *Content) *Run {
	r := NewRun("r1", 42, 1_000_000, Player{Idea: "x", Segment: SegmentB2BSaaS, Technical: true})
	r.Content = content
	return r
}

// ladderContent is channels + a family archetype/ladder, with no Messages
// templates, so dawn's day's deal never injects an unrelated arrival while a
// test is manually driving one message through the ladder.
func ladderContent() *Content {
	return &Content{
		Channels: map[string]ChannelDef{
			"whatsapp": {ID: "whatsapp", OpenMin: 3},
			"call":     {ID: "call", OpenMin: 1, Relations: map[string]bool{"parent": true}},
			"walkin":   {ID: "walkin", OpenMin: 1, Relations: map[string]bool{"parent": true}},
		},
		Archetypes: map[string]ArchetypeDef{
			// Active 0-24 (always) so this test isn't also at the mercy of
			// active-hours nudging; that's covered on its own (TestActiveHours...).
			"amma": {ID: "amma", Relation: "parent", Name: "Amma", ActiveFrom: 0, ActiveTo: 24, ReplyMinLo: 20, ReplyMinHi: 240, Ladder: "family"},
		},
		Ladders: map[string]LadderDef{
			"family": {ID: "family", Rungs: []LadderRung{
				{Channel: "call", AfterMin: 1440, OnIgnore: []Delta{{Op: "npc_disposition", Percent: -0.1}}},
				{Channel: "walkin", AfterMin: 2880, Question: "Coming for dinner?", WorkMin: 45,
					Accept:   []Outcome{{Weight: 1, Narration: "Dinner runs long."}},
					Decline:  []Outcome{{Weight: 1, Narration: "They let it go."}},
					OnIgnore: []Delta{{Op: "npc_disposition", Percent: -0.1}},
				},
			}},
		},
	}
}

// ---------- family ladder: WhatsApp -> call -> walk-in (§4.5) ----------

func TestFamilyLadderEscalatesAndAnsweringTheWalkinCloses(t *testing.T) {
	r := inboxTestRun(ladderContent())
	amma := r.findOrCreateArchNPC("amma")
	r.schedulePendingMessage(500, Message{Channel: "whatsapp", From: amma.ID, Thread: "th-amma",
		Ladder: "family", Rung: -1, IgnoreAfterMin: DefaultTuning.DefaultIgnoreAfterMin})

	// Stay away (seen=0) through the WhatsApp's ignore window: it expires,
	// unread the whole time, and the family ladder's first rung (a call) is
	// scheduled.
	r.CatchUp(r.WallAtMinute(500+DefaultTuning.DefaultIgnoreAfterMin+30), 0)
	if len(r.Inbox) != 1 || r.Inbox[0].Channel != "whatsapp" || r.Inbox[0].State != MsgMissed {
		t.Fatalf("whatsapp not expired: %+v", r.Inbox)
	}
	if len(r.Missed) != 1 {
		t.Fatalf("expected one MissedThing after the WhatsApp expired, got %d", len(r.Missed))
	}
	if n := len(r.Pending); n == 0 || r.Pending[n-1].Msg == nil || r.Pending[n-1].Msg.Channel != "call" {
		t.Fatalf("family ladder did not schedule a call: %+v", r.Pending)
	}
	callDue := r.Pending[len(r.Pending)-1].DueMin

	// Still away: the call rings nobody is there to answer, so it is missed
	// at once (§4.3), and the walk-in is scheduled next.
	r.CatchUp(r.WallAtMinute(callDue+30), 0)
	if len(r.Inbox) != 2 || r.Inbox[1].Channel != "call" || r.Inbox[1].State != MsgMissed {
		t.Fatalf("call not missed while away: %+v", r.Inbox)
	}
	if len(r.Missed) != 2 {
		t.Fatalf("expected one MissedThing per expiry (2), got %d", len(r.Missed))
	}
	if n := len(r.Pending); n == 0 || r.Pending[n-1].Msg == nil || r.Pending[n-1].Msg.Channel != "walkin" {
		t.Fatalf("family ladder did not schedule a walk-in: %+v", r.Pending)
	}
	walkinDue := r.Pending[len(r.Pending)-1].DueMin

	// Come back before the walk-in arrives: this time it rings normally.
	seenAt := r.WallAtMinute(walkinDue + 5)
	r.CatchUp(seenAt, seenAt)
	if len(r.Inbox) != 3 {
		t.Fatalf("walk-in did not arrive: %+v", r.Inbox)
	}
	walkin := r.Inbox[2]
	if walkin.Channel != "walkin" || walkin.State != MsgUnread || walkin.Ask == nil {
		t.Fatalf("walk-in should be ringing, present and answerable: %+v", walkin)
	}

	res, err := r.AnswerAsk(r.CurrentMin, 2, "accept")
	if err != nil {
		t.Fatal(err)
	}
	if r.Inbox[2].State != MsgAnswered {
		t.Fatalf("answering the walk-in should close the thread: %+v", r.Inbox[2])
	}
	if len(r.Missed) != 2 {
		t.Fatalf("answering the walk-in must not add a further MissedThing, got %d", len(r.Missed))
	}
	if res.Outcome != "Dinner runs long." {
		t.Fatalf("expected the accept branch's narration, got %q", res.Outcome)
	}
}

// ---------- calls and walk-ins: ring, miss, sleep (§4.3) ----------

func TestCallRingsThenIsMissedIfUnanswered_PresentVsAway(t *testing.T) {
	r := inboxTestRun(ladderContent())
	amma := r.findOrCreateArchNPC("amma")

	t.Run("present: rings for its converted minutes, then missed", func(t *testing.T) {
		r.schedulePendingMessage(200, Message{Channel: "call", From: amma.ID, Thread: "th-1"})
		seenAt := r.WallAtMinute(210)
		r.CatchUp(seenAt, seenAt) // present when it arrives
		call := r.Inbox[len(r.Inbox)-1]
		if call.State != MsgUnread || call.Ask == nil {
			t.Fatalf("a present call should ring, not miss at once: %+v", call)
		}
		wantRing := r.ringMinutes(DefaultTuning.CallRingSeconds)
		if call.UntilMin != call.At+wantRing {
			t.Fatalf("ring window = %d, want %d minutes", call.UntilMin-call.At, wantRing)
		}
		// Let the ring run out with nobody answering (still "present" per
		// `seen`, but nobody tapped Pick up): it is missed at its own minute.
		r.CatchUp(r.WallAtMinute(call.UntilMin+5), seenAt)
		last := r.Inbox[len(r.Inbox)-1]
		if last.State != MsgMissed {
			t.Fatalf("an unanswered call should be missed once its ring ends: %+v", last)
		}
	})

	t.Run("away: missed at once, no ring", func(t *testing.T) {
		before := len(r.Inbox)
		r.schedulePendingMessage(r.CurrentMin+50, Message{Channel: "call", From: amma.ID, Thread: "th-2"})
		r.CatchUp(r.WallAtMinute(r.CurrentMin+65), 0) // seen=0: always away
		if len(r.Inbox) != before+1 {
			t.Fatalf("expected exactly one new arrival, got %d new", len(r.Inbox)-before)
		}
		call := r.Inbox[len(r.Inbox)-1]
		if call.State != MsgMissed {
			t.Fatalf("a call arriving while away should be missed at once: %+v", call)
		}
	})
}

// TestViewExposesRingingAskBeforeOpened is the door/call banner's own data
// (§4.3, §7.5): a live call or visitor needs its Accept button's minutes
// before there is anything to "open" — it's live right now — but Subject and
// Text stay hidden either way (§13's "Left out": "a call's text before it is
// picked up").
func TestViewExposesRingingAskBeforeOpened(t *testing.T) {
	r := inboxTestRun(ladderContent())
	amma := r.findOrCreateArchNPC("amma")
	r.schedulePendingMessage(500, Message{Channel: "walkin", From: amma.ID, Thread: "th-door",
		Subject: "hidden subject nobody has read", Text: "hidden text nobody has read",
		Ask: &Ask{Question: "Coming for dinner?", WorkMin: 45,
			Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}}},
		IgnoreAfterMin: DefaultTuning.DefaultIgnoreAfterMin})
	seenAt := r.WallAtMinute(500)
	r.CatchUp(seenAt, seenAt) // present: the walk-in rings rather than missing at once

	view := r.View()
	if len(view.Inbox) != 1 {
		t.Fatalf("expected the ringing walk-in in the view, got %+v", view.Inbox)
	}
	mv := view.Inbox[0]
	// Only WorkMin — the Accept button's own minutes — is exposed before
	// pickup; the question itself and any due date stay hidden the same way
	// Subject and Text do (§13's "Left out": "the ask of an unopened
	// message"; finding, milestone 3 review).
	if mv.Ask == nil || mv.Ask.WorkMin != 45 {
		t.Fatalf("a ringing walk-in must expose its ask's work_min before it's opened: %+v", mv.Ask)
	}
	if mv.Ask.Question != "" || mv.Ask.DueAt != 0 {
		t.Fatalf("a ringing walk-in must not expose its question or due date before pickup: %+v", mv.Ask)
	}
	if mv.Subject != "" || mv.Text != "" {
		t.Fatalf("subject/text must stay hidden before pickup: %+v", mv)
	}

	// Once the ring window has passed unanswered (missed), the ask goes back
	// to hidden the ordinary, unopened way: there is nothing live to answer
	// any more.
	r.CatchUp(r.WallAtMinute(r.Inbox[0].UntilMin+5), seenAt)
	missedView := r.View().Inbox[0]
	if missedView.Ask != nil {
		t.Fatalf("a missed walk-in should not still expose its ask: %+v", missedView)
	}
}

func TestWalkinDuringSleepArrivesAtWakeMinute(t *testing.T) {
	r := inboxTestRun(ladderContent())
	amma := r.findOrCreateArchNPC("amma")
	if err := r.Sleep(r.CurrentMin, r.CurrentMin+480); err != nil {
		t.Fatal(err)
	}
	wake := r.Body.AsleepUntil
	r.schedulePendingMessage(r.CurrentMin+60, Message{Channel: "walkin", From: amma.ID, Thread: "th-sleep"})

	// Present (not away) throughout, but asleep: the walk-in must not be
	// missed at its own minute; it waits for the wake minute (§4.3). Checked
	// just after waking, still inside the walk-in's own ring window (it
	// would otherwise time out on its own, same as any unanswered ring).
	seenAt := r.WallAtMinute(wake + 5)
	r.CatchUp(seenAt, seenAt)

	var got *Message
	for i := range r.Inbox {
		if r.Inbox[i].Channel == "walkin" {
			got = &r.Inbox[i]
		}
	}
	if got == nil {
		t.Fatal("walk-in never arrived")
	}
	if got.At != wake {
		t.Fatalf("walk-in arrived at %d, want the wake minute %d", got.At, wake)
	}
	if got.State != MsgUnread {
		t.Fatalf("a walk-in delayed to the wake minute should ring normally, not be pre-missed: %+v", got)
	}
}

// ---------- decline is a tap except at the door (§3.3, §4.3) ----------

func TestDeclineIsATapExceptAtTheDoor(t *testing.T) {
	r := inboxTestRun(nil)
	r.Inbox = append(r.Inbox, Message{Channel: "call", State: MsgUnread, Ask: &Ask{
		WorkMin: 10, Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}},
	}})
	res, err := r.AnswerAsk(r.CurrentMin, 0, "decline")
	if err != nil {
		t.Fatal(err)
	}
	if res.Minutes > 5 {
		t.Fatalf("declining a call should be a tap, took %d min", res.Minutes)
	}

	r2 := inboxTestRun(nil)
	r2.Inbox = append(r2.Inbox, Message{Channel: "walkin", State: MsgUnread, Ask: &Ask{
		WorkMin: 10, Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}},
	}})
	res2, err := r2.AnswerAsk(r2.CurrentMin, 0, "decline")
	if err != nil {
		t.Fatal(err)
	}
	if res2.Minutes < 10 {
		t.Fatalf("declining a visitor at the door should still cost their talk time, took %d min", res2.Minutes)
	}
}

// ---------- a tap's own narration lands as a later reply, not at once (§4.4) ----------

func TestAcceptOnANonLiveChannelSchedulesTheReplyRatherThanLoggingItAtOnce(t *testing.T) {
	r := inboxTestRun(nil)
	r.World.Money = 5000
	r.NPCs = append(r.NPCs, NPC{ID: "npc-1", Name: "Your flatmate", Relation: "flatmate"})
	r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", From: "npc-1", Thread: "th-1", State: MsgUnread, Ask: flatmateAsk()})
	beforeLog := len(r.Log)
	res, err := r.AnswerAsk(r.CurrentMin, 0, "accept")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Log[beforeLog:] {
		if e.Kind == "answer" {
			t.Fatalf("the branch's narration should not log as an instant beat: %+v", e)
		}
	}
	found := false
	for _, p := range r.Pending {
		if p.Msg != nil && p.Msg.Thread == "th-1" && p.Msg.Text == res.Outcome {
			found = true
			if got := p.DueMin - r.CurrentMin; got < 5 || got > 60 {
				t.Fatalf("reply should land 5-60 min later, got +%d", got)
			}
		}
	}
	if !found {
		t.Fatalf("expected the branch's narration scheduled as a later reply on the thread, got %+v", r.Pending)
	}
}

func TestAcceptOnALiveCallOrVisitLogsAtOnce(t *testing.T) {
	r := inboxTestRun(nil)
	r.Inbox = append(r.Inbox, Message{Channel: "walkin", State: MsgUnread, Ask: &Ask{
		Accept: []Outcome{{Weight: 1, Narration: "A quick word at the door."}}, Decline: []Outcome{{Weight: 1}},
	}})
	if _, err := r.AnswerAsk(r.CurrentMin, 0, "accept"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range r.Log {
		if e.Kind == "answer" && e.Text == "A quick word at the door." {
			found = true
		}
	}
	if !found {
		t.Fatal("a live visit's own outcome should log at once, not be deferred as a later message")
	}
}

// ---------- the exit guard and the income cap survive a tap (rule 7, §4.4) ----------

func TestModelProposedAskCannotExitOrExceedTheIncomeCapWhenTapped(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	r.NPCs = append(r.NPCs, NPC{ID: "npc-1", Name: "Amma", Relation: "parent", Archetype: "parent"})
	res := r.Apply(Proposal{Narration: "x", Messages: []MessageProposal{
		{From: "Amma", Channel: "whatsapp", InMin: 1, Text: "Sound good?", Question: "Sound good?",
			Accept: []Outcome{{Weight: 1, Deltas: []Delta{
				{Op: "money_add", Amount: 90_000_000},
				{Op: "exit", Text: "sold"},
			}}},
			Decline: []Outcome{{Weight: 1}},
		},
	}}, Source{Kind: "llm"})
	if len(res.Rejected) != 0 {
		t.Fatalf("the message itself should be scheduled: %+v", res.Rejected)
	}
	if len(r.Pending) != 1 || r.Pending[0].Msg == nil {
		t.Fatalf("expected the message scheduled, got %+v", r.Pending)
	}
	due := r.Pending[0].DueMin
	r.CatchUp(r.WallAtMinute(due+5), r.WallAtMinute(due+5))
	if len(r.Inbox) != 1 || r.Inbox[0].Ask == nil {
		t.Fatalf("expected the ask to have arrived: %+v", r.Inbox)
	}
	before := r.World.Money
	if _, err := r.AnswerAsk(r.CurrentMin, 0, "accept"); err != nil {
		t.Fatal(err)
	}
	if r.Status == "exited" {
		t.Fatal("tapping Accept on the model's own ask ended the run (rule 7 violated)")
	}
	if r.World.Money != before {
		t.Fatalf("money changed by %d, want 0 (an LLM branch may not exceed the per-turn income cap)", r.World.Money-before)
	}
}

// ---------- Accept/Decline: no model call, deterministic replay, funds (§4.4) ----------

func flatmateAsk() *Ask {
	return &Ask{Question: "Electricity share ₹1800 by Sat?",
		Accept:  []Outcome{{Weight: 1, Narration: "Thanks, settled.", Deltas: []Delta{{Op: "money_add", Amount: -1800}}}},
		Decline: []Outcome{{Weight: 1, Narration: "Ok, no worries."}},
	}
}

func TestAnswerAskMakesNoModelCallAndReplaysTheSameBranch(t *testing.T) {
	// AnswerAsk's whole contract is that it never touches the LLM: it takes
	// no Narrator/Client at all, so "zero model calls" is true by
	// construction. What a test can check is the roll itself: same seed,
	// same sequence of prior draws -> the same branch every time (§1's "rolls
	// are owned by the engine's seeded RNG").
	run := func() (Result, int64) {
		r := inboxTestRun(nil)
		r.World.Money = 5000
		r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", State: MsgUnread, Ask: flatmateAsk()})
		res, err := r.AnswerAsk(r.CurrentMin, 0, "accept")
		if err != nil {
			t.Fatal(err)
		}
		return res, r.World.Money
	}
	res1, money1 := run()
	res2, money2 := run()
	if res1.ChosenOutcome != res2.ChosenOutcome || money1 != money2 {
		t.Fatalf("replay diverged: (%d, %d) vs (%d, %d)", res1.ChosenOutcome, money1, res2.ChosenOutcome, money2)
	}
	if money1 != 5000-1800 {
		t.Fatalf("accept should have deducted 1800, balance = %d", money1)
	}
	if res1.Outcome != "Thanks, settled." {
		t.Fatalf("expected the accept branch's narration, got %q", res1.Outcome)
	}
}

// TestAnswerAskReplayPicksTheSameWeightedBranchAcrossIndependentRuns
// strengthens the replay guarantee above: flatmateAsk's own accept branch
// has exactly one outcome, so Pick always returns 0 there and the property
// can't actually fail (finding, milestone 2 review). With several
// equal-weight outcomes, only a genuinely seeded, replayable roll keeps
// landing on the same one every time.
func TestAnswerAskReplayPicksTheSameWeightedBranchAcrossIndependentRuns(t *testing.T) {
	ask := func() *Ask {
		return &Ask{Question: "which?", Decline: []Outcome{{Weight: 1}}, Accept: []Outcome{
			{Weight: 1, Narration: "outcome A"},
			{Weight: 1, Narration: "outcome B"},
			{Weight: 1, Narration: "outcome C"},
		}}
	}
	run := func() int {
		r := inboxTestRun(nil)
		r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", State: MsgUnread, Ask: ask()})
		res, err := r.AnswerAsk(r.CurrentMin, 0, "accept")
		if err != nil {
			t.Fatal(err)
		}
		return res.ChosenOutcome
	}
	first := run()
	for i := 0; i < 20; i++ {
		if got := run(); got != first {
			t.Fatalf("replay %d chose outcome %d, want %d (same seed, same prior draws)", i, got, first)
		}
	}
}

func TestAcceptWithInsufficientFundsSendsPaymentFailedAndLeavesAskOpen(t *testing.T) {
	r := inboxTestRun(nil)
	r.World.Money = 1000
	r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", State: MsgRead, Ask: flatmateAsk()})

	res, err := r.AnswerAsk(r.CurrentMin, 0, "accept")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("no delta should apply when the payment fails: %+v", res.Applied)
	}
	if r.World.Money != 1000 {
		t.Fatalf("balance changed on a failed payment: %d", r.World.Money)
	}
	if r.Inbox[0].State != MsgRead {
		t.Fatalf("the ask should stay open on a failed payment: %+v", r.Inbox[0])
	}
	found := false
	for _, m := range r.Inbox {
		if m.Channel == "sms" && m.Text == "Payment failed: insufficient balance" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no 'Payment failed' SMS arrived: %+v", r.Inbox)
	}
}

// ---------- the model's own asks: who can ask (§4.4) ----------

func modelMessageContent() *Content {
	return &Content{
		Channels: map[string]ChannelDef{
			"whatsapp": {ID: "whatsapp", OpenMin: 3},
			"linkedin": {ID: "linkedin", OpenMin: 8, Feed: true, Relations: map[string]bool{"chartered accountant": true}},
		},
		Archetypes: map[string]ArchetypeDef{
			"ca":     {ID: "ca", Relation: "chartered accountant", ReplyMinLo: 90, ReplyMinHi: 300},
			"parent": {ID: "parent", Relation: "parent", ReplyMinLo: 20, ReplyMinHi: 240},
		},
	}
}

func askOutcomes() ([]Outcome, []Outcome) {
	return []Outcome{{Weight: 1, Narration: "ok"}}, []Outcome{{Weight: 1, Narration: "not ok"}}
}

func TestModelMessageRejectedFromAStranger(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	accept, decline := askOutcomes()
	res := r.Apply(Proposal{Narration: "x", Messages: []MessageProposal{
		{From: "Nobody", Channel: "whatsapp", InMin: 60, Text: "hi", Question: "Sound good?", Accept: accept, Decline: decline},
	}}, Source{Kind: "llm"})
	if len(res.Rejected) != 1 {
		t.Fatalf("expected the message rejected (unknown sender), got %+v", res.Rejected)
	}
	if len(r.Pending) != 0 {
		t.Fatalf("a rejected message must not be scheduled: %+v", r.Pending)
	}
}

func TestModelMessageRejectedWithABranchMissing(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	r.NPCs = append(r.NPCs, NPC{ID: "npc-1", Name: "Amma", Relation: "parent", Archetype: "parent"})
	accept, _ := askOutcomes()
	res := r.Apply(Proposal{Narration: "x", Messages: []MessageProposal{
		{From: "Amma", Channel: "whatsapp", InMin: 60, Text: "hi", Question: "Sound good?", Accept: accept}, // no Decline
	}}, Source{Kind: "llm"})
	if len(res.Rejected) != 1 {
		t.Fatalf("expected the message rejected (branch missing), got %+v", res.Rejected)
	}
}

func TestModelMessageRejectedWhenChannelDoesNotReachThatRelation(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	r.NPCs = append(r.NPCs, NPC{ID: "npc-1", Name: "Amma", Relation: "parent", Archetype: "parent"})
	accept, decline := askOutcomes()
	res := r.Apply(Proposal{Narration: "x", Messages: []MessageProposal{
		// LinkedIn only reaches a chartered accountant in this content, not a parent.
		{From: "Amma", Channel: "linkedin", InMin: 60, Text: "hi", Question: "Sound good?", Accept: accept, Decline: decline},
	}}, Source{Kind: "llm"})
	if len(res.Rejected) != 1 {
		t.Fatalf("expected the message rejected (channel/relation), got %+v", res.Rejected)
	}
}

func TestModelMessageAllowedFromACAIntroducedThisSameAction(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	accept, decline := askOutcomes()
	res := r.Apply(Proposal{Narration: "x",
		NPCs: []NPCProposal{{Name: "Ramesh", Relation: "chartered accountant"}},
		Messages: []MessageProposal{
			{From: "Ramesh", Channel: "whatsapp", InMin: 5, Text: "Shall I register your Pvt Ltd?",
				Question: "Shall I register your Pvt Ltd? ₹6,999", Accept: accept, Decline: decline},
		},
	}, Source{Kind: "llm"})
	if len(res.Rejected) != 0 {
		t.Fatalf("a CA this action just introduced should be allowed to ask: %+v", res.Rejected)
	}
	if len(r.Pending) != 1 {
		t.Fatalf("expected the message scheduled, got %d pending", len(r.Pending))
	}
}

// ---------- Reply…: settle only when the model says so; reply_min floor (§4.4) ----------

func TestReplySettlesOnlyWhenTheModelSaysSo(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	r.NPCs = append(r.NPCs, NPC{ID: "npc-1", Name: "Ramesh", Relation: "chartered accountant", Archetype: "ca"})
	accept, decline := askOutcomes()
	r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", From: "npc-1", State: MsgRead,
		Ask: &Ask{Question: "Shall I file this?", Accept: accept, Decline: decline}})

	// A reply with no settle: the ask stays open.
	res := r.Apply(Proposal{Narration: "x", AboutIdx: 0}, Source{Kind: "llm"})
	if len(res.Rejected) != 0 {
		t.Fatalf("a plain reply should not be rejected: %+v", res.Rejected)
	}
	if r.Inbox[0].State == MsgAnswered {
		t.Fatal("a reply with no settle must not close the ask")
	}

	// A reply that settles it: the ask closes.
	r.Apply(Proposal{Narration: "y", AboutIdx: 0, Settle: "accept"}, Source{Kind: "llm"})
	if r.Inbox[0].State != MsgAnswered {
		t.Fatalf("settle: accept should close the ask: %+v", r.Inbox[0])
	}
}

// ---------- reminders: a seen deadline, never an unread one (§4.5) ----------

func TestRemindersOnlyForASeenDeadline(t *testing.T) {
	r := inboxTestRun(&Content{Channels: map[string]ChannelDef{"whatsapp": {ID: "whatsapp", OpenMin: 3}, "email": {ID: "email", OpenMin: 5}}})
	// day 5, noon: due = 5*1440 + (12h - 6h) = 7560.
	due := int64(5*1440 + 360)
	r.Inbox = append(r.Inbox,
		Message{Channel: "whatsapp", Subject: "Invoice due", DueAt: due, State: MsgUnread},
		Message{Channel: "email", Subject: "Also due", DueAt: due, State: MsgUnread},
	)
	if _, err := r.Open(r.CurrentMin, "whatsapp"); err != nil {
		t.Fatal(err)
	}
	if r.Inbox[0].State != MsgRead || r.Inbox[1].State != MsgUnread {
		t.Fatalf("only the opened channel's message should be read: %+v", r.Inbox)
	}
	if len(r.Pending) != 2 {
		t.Fatalf("a seen deadline should get exactly 2 reminders (9pm before, 60 min before), got %d: %+v", len(r.Pending), r.Pending)
	}
	wantNightBefore := int64(4*1440 + 900) // day 4, 9pm
	wantHourBefore := due - 60
	got := map[int64]bool{r.Pending[0].DueMin: true, r.Pending[1].DueMin: true}
	if !got[wantNightBefore] || !got[wantHourBefore] {
		t.Fatalf("reminder times = %v, want {%d, %d}", got, wantNightBefore, wantHourBefore)
	}
	for _, p := range r.Pending {
		if p.Msg == nil || p.Msg.Channel != "reminder" {
			t.Fatalf("pending is not a reminder: %+v", p)
		}
	}
}

// TestSMSAndRemindersNeverExpireOnTheirOwn is the fix for a finding:
// expireAt returned At+IgnoreAfterMin, not 0, for a message with neither a
// stated deadline nor an ignore window (every salary/debit SMS, every
// reminder), so it expired — and was recorded as a MissedThing — the very
// next tick after it arrived.
func TestSMSAndRemindersNeverExpireOnTheirOwn(t *testing.T) {
	r := inboxTestRun(nil)
	r.pushMessage(Message{Channel: "sms", Sender: "Bank", At: r.CurrentMin, Text: "Credited: ₹50,000"})
	r.schedulePendingMessage(r.CurrentMin+10, Message{Channel: "reminder", Text: "a reminder"})
	before := len(r.Missed)
	r.CatchUp(r.WallAtMinute(r.CurrentMin+30*1440), 0)
	for _, m := range r.Inbox {
		if (m.Channel == "sms" || m.Channel == "reminder") && m.State == MsgMissed {
			t.Fatalf("an SMS/reminder should never expire on its own: %+v", m)
		}
	}
	if len(r.Missed) != before {
		t.Fatalf("an SMS/reminder should add no MissedThing, got %d new", len(r.Missed)-before)
	}
}

// ---------- a template's own thread must not re-nag while still open (§4.6) ----------

func openThreadTestContent() *Content {
	return &Content{
		Channels:   map[string]ChannelDef{"whatsapp": {ID: "whatsapp", OpenMin: 3}},
		Archetypes: map[string]ArchetypeDef{"flatmate": {ID: "flatmate", Relation: "flatmate", Name: "Your flatmate", ActiveFrom: 7, ActiveTo: 22}},
		Messages: []MessageTemplate{
			{ID: "flatmate.ask", Role: "flatmate", Channel: "whatsapp", Weight: 1,
				Question: "₹1800 by Sat?", Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}}},
		},
	}
}

func TestDealDayDoesNotReopenAThreadStillWaitingOnTheFounder(t *testing.T) {
	r := inboxTestRun(openThreadTestContent())
	r.dealDay()
	if len(r.Pending) != 1 {
		t.Fatalf("expected exactly one dealt template, got %+v", r.Pending)
	}
	r.CatchUp(r.WallAtMinute(r.Pending[0].DueMin+5), 0)
	arrived := 0
	for _, m := range r.Inbox {
		if m.Template == "flatmate.ask" {
			arrived++
		}
	}
	if arrived != 1 {
		t.Fatalf("expected the template to have arrived exactly once, got %d", arrived)
	}

	// Left unread, its thread is still open: dealing again must not start a
	// second one from the same template (finding, milestone 2 review: the
	// flatmate used to ask for the same ₹1,800 again every single day
	// regardless of whether yesterday's ask was ever answered).
	r.dealDay()
	count := arrived
	for _, p := range r.Pending {
		if !p.Fired && p.Msg != nil && p.Msg.Template == "flatmate.ask" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("re-dealt a template whose thread is still open, count=%d", count)
	}
}

// ---------- a sender isn't created until their message actually arrives (§13) ----------

func TestDealtSenderIsNotCreatedUntilTheMessageArrives(t *testing.T) {
	c := &Content{
		Channels:   map[string]ChannelDef{"whatsapp": {ID: "whatsapp", OpenMin: 3}},
		Archetypes: map[string]ArchetypeDef{"landlord": {ID: "landlord", Relation: "landlord", Name: "The landlord", ActiveFrom: 7, ActiveTo: 22}},
		Messages:   []MessageTemplate{{ID: "landlord.ping", Role: "landlord", Channel: "whatsapp", Weight: 1}},
	}
	r := inboxTestRun(c)
	r.dealDay()
	if len(r.Pending) != 1 {
		t.Fatalf("expected exactly one dealt template, got %+v", r.Pending)
	}
	if len(r.NPCs) != 0 {
		t.Fatalf("the sender must not exist before their message arrives: %+v", r.NPCs)
	}
	if r.Pending[0].Msg.Role != "landlord" {
		t.Fatalf("a pending dealt message should carry the archetype on Role, not an already-resolved From: %+v", r.Pending[0].Msg)
	}
	r.CatchUp(r.WallAtMinute(r.Pending[0].DueMin+5), 0)
	if len(r.NPCs) != 1 || r.NPCs[0].Name != "The landlord" {
		t.Fatalf("expected the sender created once the message actually arrived: %+v", r.NPCs)
	}
}

// ---------- the opening hand: a fresh run isn't empty until dawn (§6) ----------

func TestDealOpeningHandSeedsThreeOrFourArrivalsSoonAfterStart(t *testing.T) {
	c := &Content{
		Channels: map[string]ChannelDef{"whatsapp": {ID: "whatsapp", OpenMin: 3}, "email": {ID: "email", OpenMin: 5}},
		Archetypes: map[string]ArchetypeDef{
			"amma":      {ID: "amma", Relation: "parent", Name: "Amma", ActiveFrom: 0, ActiveTo: 24},
			"manager":   {ID: "manager", Relation: "manager", Name: "Your manager", ActiveFrom: 0, ActiveTo: 24},
			"colleague": {ID: "colleague", Relation: "colleague", Name: "Priya", ActiveFrom: 0, ActiveTo: 24},
			"friend":    {ID: "friend", Relation: "friend", Name: "Rahul", ActiveFrom: 0, ActiveTo: 24},
			"fifth":     {ID: "fifth", Relation: "friend", Name: "Someone else", ActiveFrom: 0, ActiveTo: 24},
		},
		Messages: []MessageTemplate{
			{ID: "family.checkin", Role: "amma", Channel: "whatsapp", Weight: 1},
			{ID: "manager.tomorrow", Role: "manager", Channel: "email", Weight: 1},
			{ID: "colleague.checkin", Role: "colleague", Channel: "whatsapp", Weight: 1},
			{ID: "friend.weekend", Role: "friend", Channel: "whatsapp", Weight: 1},
			{ID: "fifth.extra", Role: "fifth", Channel: "whatsapp", Weight: 1},
		},
	}
	r := inboxTestRun(c)
	r.DealOpeningHand()

	if n := len(r.Pending); n < 3 || n > 4 {
		t.Fatalf("expected 3-4 opening arrivals, got %d: %+v", n, r.Pending)
	}
	for _, p := range r.Pending {
		if p.Msg == nil {
			t.Fatalf("expected every opening arrival to carry a message: %+v", p)
		}
		// "at or shortly after the start minute, so they arrive during the
		// first few in-game hours" (docs/GAME_SCREEN.md #6): within 3 hours,
		// never before "now".
		if p.DueMin < r.CurrentMin || p.DueMin > r.CurrentMin+180 {
			t.Fatalf("opening arrival due at %d, want within [%d, %d]", p.DueMin, r.CurrentMin, r.CurrentMin+180)
		}
	}

	// A run with no content dealt (an old test, or content not wired yet)
	// degrades to nothing, same as dealDay.
	r2 := inboxTestRun(nil)
	r2.DealOpeningHand()
	if len(r2.Pending) != 0 {
		t.Fatalf("expected no opening hand with nil content, got %+v", r2.Pending)
	}
}

// ---------- a question-only reminder falls back to the ask itself (§4.5) ----------

func TestReminderFallsBackToTheAskQuestionWhenThereIsNoSubjectOrText(t *testing.T) {
	r := inboxTestRun(nil)
	due := r.CurrentMin + 200
	r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", State: MsgUnread, DueAt: due,
		Ask: &Ask{Question: "₹1800 by Sat?", Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}}}})
	if _, err := r.Open(r.CurrentMin, "whatsapp"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range r.Pending {
		if p.Msg != nil && p.Msg.Channel == "reminder" && p.Msg.Text == "₹1800 by Sat?" {
			found = true
		}
	}
	if !found {
		t.Fatalf("reminder should fall back to the ask's own question, got %+v", r.Pending)
	}
}

// ---------- the day's deal: active hours, heat, call/walk-in pairing (§4.6) ----------

func dealTestContent() *Content {
	c := &Content{
		Channels: map[string]ChannelDef{
			"whatsapp": {ID: "whatsapp", OpenMin: 3},
			"call":     {ID: "call", OpenMin: 1, Relations: map[string]bool{"agency project manager": true}},
			"walkin":   {ID: "walkin", OpenMin: 1, Relations: map[string]bool{"landlord": true}},
		},
		Archetypes: map[string]ArchetypeDef{
			"amma":     {ID: "amma", Relation: "parent", ActiveFrom: 8, ActiveTo: 20},
			"agency":   {ID: "agency", Relation: "agency project manager", ActiveFrom: 9, ActiveTo: 18},
			"landlord": {ID: "landlord", Relation: "landlord", ActiveFrom: 10, ActiveTo: 16},
		},
		Messages: []MessageTemplate{
			{ID: "call.checkin", Role: "agency", Channel: "call", Weight: 1},
			{ID: "walkin.visit", Role: "landlord", Channel: "walkin", Weight: 1},
		},
	}
	// A generous pool of ambient WhatsApp filler, so a storm day (up to 16
	// drawn) can actually draw more than a calm day (at most 7) instead of
	// both saturating at a too-small pool (finding while writing this test).
	// 48, not 16: each filler stays "open" (undrawable again, per
	// templateThreadOpen) for about a day once dealt, since nothing here
	// ever opens WhatsApp to read it, so roughly half the pool is on
	// cooldown on any given day — 48 leaves storm's 16-draw plenty of
	// still-eligible filler even so.
	for i := 0; i < 48; i++ {
		c.Messages = append(c.Messages, MessageTemplate{
			ID: fmt.Sprintf("filler.%d", i), Role: "amma", Channel: "whatsapp", Weight: 1,
		})
	}
	return c
}

func TestActiveHoursHeatAndCallWalkinPairingOverSeededDays(t *testing.T) {
	r := inboxTestRun(dealTestContent())
	var calmCounts, stormCounts []int
	prev := 0
	for day := 1; day <= 60; day++ {
		r.CatchUp(r.WallAtMinute(int64(day)*1440+1), 0)
		today := r.Pending[prev:]
		prev = len(r.Pending)
		hasCall, hasWalkin := false, false
		for _, p := range today {
			if p.Msg == nil {
				continue
			}
			// The sender's NPC isn't created until arriveMessage runs (a
			// still-pending dealt message carries the archetype id on Role
			// instead; see Message.Role).
			archetype := p.Msg.Role
			if archetype == "" {
				if npc := r.findNPCByID(p.Msg.From); npc != nil {
					archetype = npc.Archetype
				}
			}
			if archetype == "" {
				t.Fatalf("dealt message has no archetype to check active hours against: %+v", p.Msg)
			}
			arch := r.Content.Archetypes[archetype]
			hour := minuteOfDay(p.DueMin) / 60
			if hour < arch.ActiveFrom || hour >= arch.ActiveTo {
				t.Fatalf("day %d: %s arrived at hour %d, outside %s's active %d-%d", day, p.Msg.Channel, hour, archetype, arch.ActiveFrom, arch.ActiveTo)
			}
			switch p.Msg.Channel {
			case "call":
				hasCall = true
			case "walkin":
				hasWalkin = true
			}
		}
		if !hasCall || !hasWalkin {
			t.Fatalf("day %d: an eligible caller and visitor exist every day, but got call=%v walkin=%v", day, hasCall, hasWalkin)
		}
		if r.Heat == "storm" {
			stormCounts = append(stormCounts, len(today))
		} else {
			calmCounts = append(calmCounts, len(today))
		}
	}
	if len(calmCounts) == 0 || len(stormCounts) == 0 {
		t.Fatalf("expected both calm and storm days over 60 days: calm=%d storm=%d", len(calmCounts), len(stormCounts))
	}
	avg := func(xs []int) float64 {
		sum := 0
		for _, x := range xs {
			sum += x
		}
		return float64(sum) / float64(len(xs))
	}
	calmAvg, stormAvg := avg(calmCounts), avg(stormCounts)
	if stormAvg <= 2*calmAvg {
		t.Fatalf("storm days should average more than 2x calm days' arrivals: calm=%.2f storm=%.2f", calmAvg, stormAvg)
	}
}

// ---------- thread ids are opaque (§13) ----------

func TestThreadIDsAreOpaque(t *testing.T) {
	r := inboxTestRun(nil)
	a, b := r.newThread(), r.newThread()
	if a == b {
		t.Fatalf("newThread produced the same id twice: %q", a)
	}
	if !strings.HasPrefix(a, "h") || !strings.HasPrefix(b, "h") {
		t.Fatalf("expected opaque \"h\"+counter ids, got %q, %q", a, b)
	}

	// A dealt template's own id must never appear in the thread it starts:
	// MessageView.Thread leaves View() even for an unopened message, so
	// "th-<template id>-..." used to spell out the hidden template before
	// the player had paid to open the message (finding, milestone 2 review).
	tmpl := MessageTemplate{ID: "landlord.walkin.super_secret_template_id", Channel: "whatsapp", Weight: 1}
	r.dealTemplate(&tmpl, r.dayActiveMinute(tmpl.Role))
	if len(r.Pending) == 0 || r.Pending[len(r.Pending)-1].Msg == nil {
		t.Fatal("expected the template to be scheduled")
	}
	if thread := r.Pending[len(r.Pending)-1].Msg.Thread; strings.Contains(thread, "super_secret_template_id") {
		t.Fatalf("thread id %q leaks the template id", thread)
	}
}

// ---------- thread ledger: opened history only, last 3 (§7.3, §13) ----------

func TestThreadLedgerShowsOnlyOpenedPriorMessagesOnTheSameThread(t *testing.T) {
	r := inboxTestRun(&Content{Channels: map[string]ChannelDef{"whatsapp": {ID: "whatsapp", OpenMin: 3}}})
	r.CurrentMin = 400
	r.Inbox = append(r.Inbox,
		Message{Channel: "whatsapp", Thread: "th1", Subject: "one", At: 100, State: MsgAnswered, Opened: true},
		Message{Channel: "whatsapp", Thread: "th1", Subject: "secret", At: 200, State: MsgUnread, Opened: false},
		Message{Channel: "whatsapp", Thread: "th1", Subject: "current", At: 300, State: MsgRead, Opened: true},
		Message{Channel: "whatsapp", Thread: "th2", Subject: "other thread", At: 150, State: MsgAnswered, Opened: true},
	)
	v := r.View()
	ledger := v.Inbox[2].Ledger // the "current" message, index 2
	if len(ledger) != 1 {
		t.Fatalf("expected 1 prior opened message on the same thread, got %+v", ledger)
	}
	for _, line := range ledger {
		if strings.Contains(line, "secret") || strings.Contains(line, "other thread") {
			t.Fatalf("ledger leaked an unopened or cross-thread message: %q", line)
		}
	}
	if !strings.Contains(ledger[0], "one") {
		t.Fatalf("ledger missing the opened prior message: %+v", ledger)
	}
}

// ---------- Open: read receipts, redaction lift, doomscroll (§3.3, §7.3) ----------

func TestOpenMarksTheChannelReadAndLiftsRedactionOnlyThere(t *testing.T) {
	r := inboxTestRun(&Content{Channels: map[string]ChannelDef{"whatsapp": {ID: "whatsapp", OpenMin: 3}, "email": {ID: "email", OpenMin: 5}}})
	r.Inbox = append(r.Inbox,
		Message{Channel: "whatsapp", Subject: "s1", Text: "t1", State: MsgUnread},
		Message{Channel: "email", Subject: "s2", Text: "t2", State: MsgUnread},
	)
	before := r.CurrentMin
	minutes, err := r.Open(before, "whatsapp")
	if err != nil {
		t.Fatal(err)
	}
	if minutes != 3 {
		t.Fatalf("open cost = %d, want the channel's 3", minutes)
	}
	if r.CurrentMin != before+3 {
		t.Fatalf("Open did not spend its minutes: %d -> %d", before, r.CurrentMin)
	}
	if r.Inbox[0].State != MsgRead || !r.Inbox[0].Opened {
		t.Fatalf("whatsapp message should now be read/opened: %+v", r.Inbox[0])
	}
	if r.Inbox[1].State != MsgUnread || r.Inbox[1].Opened {
		t.Fatalf("email message must stay untouched by opening a different channel: %+v", r.Inbox[1])
	}
	v := r.View()
	if v.Inbox[0].Subject != "s1" || v.Inbox[0].Text != "t1" {
		t.Fatalf("opened message's content should now be visible: %+v", v.Inbox[0])
	}
	if v.Inbox[1].Subject != "" || v.Inbox[1].Text != "" {
		t.Fatalf("unopened message's content must stay hidden: %+v", v.Inbox[1])
	}
}

// TestOpenPhoneChecksBothCallAndWalkinForOneCharge guards a finding: the
// Phone app tile shows both a call and a walk-in in one list, so opening it
// must check both channels for the one charge the tile promises, not the
// call channel's cost twice over.
func TestOpenPhoneChecksBothCallAndWalkinForOneCharge(t *testing.T) {
	r := inboxTestRun(&Content{Channels: map[string]ChannelDef{"call": {ID: "call", OpenMin: 1}, "walkin": {ID: "walkin", OpenMin: 1}}})
	r.Inbox = append(r.Inbox,
		Message{Channel: "call", State: MsgAnswered, Sender: "Papa"},
		Message{Channel: "walkin", State: MsgUnread, Sender: "Amma", At: r.CurrentMin},
	)
	before := r.CurrentMin
	minutes, err := r.Open(before, "phone")
	if err != nil {
		t.Fatal(err)
	}
	if minutes != 1 {
		t.Fatalf("opening Phone cost %d minutes, want the channel's own 1 (not the two channels' 1+1)", minutes)
	}
	if !r.Inbox[1].Opened || r.Inbox[1].State != MsgRead {
		t.Fatalf("the walk-in should be marked read/opened too: %+v", r.Inbox[1])
	}
}

// TestOpenSkipsALiveRingingCallOrWalkin guards a finding: opening the Phone
// app (or "call"/"walkin" directly) while something is still ringing must
// leave it unread — there is nothing to "open" yet, it's live — or the
// banner disappears (it keys off state == "unread") and the ring expires
// unanswered while the player is looking straight at it.
func TestOpenSkipsALiveRingingCallOrWalkin(t *testing.T) {
	r := inboxTestRun(&Content{Channels: map[string]ChannelDef{"call": {ID: "call", OpenMin: 1}, "walkin": {ID: "walkin", OpenMin: 1}}})
	r.Inbox = append(r.Inbox, Message{Channel: "call", State: MsgUnread, Sender: "Papa",
		At: r.CurrentMin, UntilMin: r.CurrentMin + 8,
		Ask: &Ask{Question: "Pick up?", Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}}}})

	if _, err := r.Open(r.CurrentMin, "phone"); err != nil {
		t.Fatal(err)
	}
	if r.Inbox[0].State != MsgUnread || r.Inbox[0].Opened {
		t.Fatalf("a still-ringing call must stay unread/unopened after opening Phone: %+v", r.Inbox[0])
	}

	// Once the ring has run out (expireDue, the ordinary tick-time expiry),
	// opening the app no longer finds anything live to skip.
	r.CurrentMin += 20
	r.expireDue(r.CurrentMin)
	if r.Inbox[0].State != MsgMissed {
		t.Fatalf("expected the unanswered ring to have expired by now: %+v", r.Inbox[0])
	}
	if _, err := r.Open(r.CurrentMin, "phone"); err != nil {
		t.Fatal(err)
	}
}

func TestDoomscrollOnlyRollsOnAFeedChannel(t *testing.T) {
	r := inboxTestRun(&Content{Channels: map[string]ChannelDef{
		"linkedin": {ID: "linkedin", OpenMin: 8, Feed: true},
		"email":    {ID: "email", OpenMin: 5, Feed: false},
	}})
	r.Body.Energy = 0 // p = base(0.15) + spread(0.35) = 0.5 at E 0: a hit is likely within a few tries
	hit := false
	for i := 0; i < 200 && !hit; i++ {
		before := r.CurrentMin
		minutes, err := r.Open(before, "linkedin")
		if err != nil {
			t.Fatal(err)
		}
		if minutes > int64(DefaultTuning.DoomscrollMinExtra) {
			hit = true
		}
	}
	if !hit {
		t.Fatal("expected at least one doomscroll hit over 200 tries at E 0 on a feed channel")
	}
	// A non-feed channel never rolls, however low energy is.
	for i := 0; i < 50; i++ {
		minutes, err := r.Open(r.CurrentMin, "email")
		if err != nil {
			t.Fatal(err)
		}
		if minutes != 5 {
			t.Fatalf("a non-feed channel should never take longer than its own open cost, got %d", minutes)
		}
	}
}

// ---------- LetGo: papers only (§4.4) ----------

func TestLetGoRefusedForANonPaperMessage(t *testing.T) {
	r := inboxTestRun(nil)
	r.Inbox = append(r.Inbox, Message{Channel: "whatsapp", State: MsgUnread})
	if err := r.LetGo(0); err == nil {
		t.Fatal("LetGo should refuse anything that isn't a paper")
	}
}

// ---------- the manager ladder: noticed, not scheduled from a message (§4.5) ----------

func TestManagerLadderTriggersFromStartupWorkInOfficeHours(t *testing.T) {
	r := inboxTestRun(&Content{
		Channels:   map[string]ChannelDef{"call": {ID: "call", OpenMin: 1}, "email": {ID: "email", OpenMin: 5}},
		Archetypes: map[string]ArchetypeDef{"manager": {ID: "manager", Relation: "manager", ActiveFrom: 0, ActiveTo: 24}},
		Ladders: map[string]LadderDef{"manager": {ID: "manager", Rungs: []LadderRung{
			{Channel: "call", AfterMin: 0, Question: "Got a minute?", Accept: []Outcome{{Weight: 1}}, Decline: []Outcome{{Weight: 1}}},
			{Channel: "email", AfterMin: 1440},
		}}},
	})
	r.Job = Job{Status: "employed", From: 600, To: 1140} // 10am-7pm weekday
	// A Monday at 11am, inside the 10am-7pm office hours the job's From/To set above.
	monday := r.CurrentMin
	for r.Weekday(monday) != 1 { // time.Monday == 1
		monday += 1440
	}
	t0 := monday - MinuteOfDay(monday) + 11*60 // that Monday, 11:00 (midnight + 660 min)
	r.Busy = &Busy{Kind: "work", StartMin: t0, UntilMin: t0 + 6000}
	found := false
	for tries := 0; tries < 500 && !found; tries++ {
		r.tick(t0+int64(tries)*60, 60, false, &DayReport{})
		for _, m := range r.Inbox {
			if m.Ladder == "manager" {
				found = true
			}
		}
		for _, p := range r.Pending {
			if p.Msg != nil && p.Msg.Ladder == "manager" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("expected the manager ladder to trigger within 500 hourly rolls at p=0.05 (vanishingly unlikely not to)")
	}
}

// ---------- the 1st: salary and obligations as SMS (§4.6) ----------

func TestTheFirstCreditsSalaryAndDebitsObligationsAsSMS(t *testing.T) {
	r := NewRun("r1", 1, 1_000_000+86_400_000, Player{ // 1970-01-02: day 30 is 1970-02-01
		MonthlySalary:      50_000,
		MonthlyObligations: []Obligation{{Label: "rent", Amount: 20_000}},
	})
	r.TimeScaleMs = 1000
	before := r.World.Money
	reps := r.CatchUp(r.StartedAt+30*1000, 0)
	if r.World.Money != before+50_000-20_000 {
		t.Fatalf("money = %d, want %d", r.World.Money, before+50_000-20_000)
	}
	credited, debited := false, false
	for _, m := range r.Inbox {
		if m.Channel != "sms" {
			continue
		}
		if m.Text == "Credited: ₹50,000" {
			credited = true
		}
		if m.Text == "Debited: ₹20,000 (rent)" {
			debited = true
		}
	}
	if !credited || !debited {
		t.Fatalf("expected a salary-credit and a rent-debit SMS, got %+v", r.Inbox)
	}
	if reps[len(reps)-1].Bills != 20_000 {
		t.Fatalf("day report bills = %d, want 20000", reps[len(reps)-1].Bills)
	}
}

func TestProposedMessageArrivalIsFlooredAtTheSendersReplyMin(t *testing.T) {
	r := inboxTestRun(modelMessageContent())
	r.NPCs = append(r.NPCs, NPC{ID: "npc-1", Name: "Ramesh", Relation: "chartered accountant", Archetype: "ca"})
	start := r.CurrentMin
	r.Apply(Proposal{Narration: "x", Messages: []MessageProposal{
		{From: "Ramesh", Channel: "whatsapp", InMin: 1, Text: "will confirm"}, // 1 min: below ca's reply_min floor of 90
	}}, Source{Kind: "llm"})
	if len(r.Pending) != 1 {
		t.Fatalf("expected one scheduled message, got %d", len(r.Pending))
	}
	if got := r.Pending[0].DueMin - start; got < 90 {
		t.Fatalf("the answer landed %d min later, want at least reply_min (90)", got)
	}
}
