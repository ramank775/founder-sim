package engine

import (
	"fmt"
	"strings"
)

// This file is the content-driven half of the inbox: the day's deal of
// ambient arrivals, heat, active hours and the escalation ladders
// (docs/GAME_SCREEN.md §4.5-§4.6). It reads Run.Content, which the game
// layer sets from kb before every CatchUp; a nil Content (an old test, or a
// deployment with no such content yet) simply deals nothing, degrading
// gracefully rather than crashing.

// templateEligible checks the gates §4.6 names: segment (via the channel's
// weight), technical, job, has_users, from-day-N-on and a disposition floor.
func (r *Run) templateEligible(m *MessageTemplate) bool {
	if m.Technical != nil && *m.Technical != r.Player.Technical {
		return false
	}
	if m.Job != "" && m.Job != r.Job.Status {
		return false
	}
	if m.HasUsers != nil && *m.HasUsers != (r.World.Users > 0) {
		return false
	}
	if m.MinDay > 0 && r.CurrentDay < m.MinDay {
		return false
	}
	if m.DispositionBelow != nil {
		npc := r.findArchetypeNPC(m.Role)
		if npc == nil || npc.Disposition >= *m.DispositionBelow {
			return false
		}
	}
	if r.templateThreadOpen(m.ID) {
		// Don't start a second thread from the same template while an
		// earlier one is still waiting on the founder: with only a handful
		// of templates shipped so far, dealing every eligible one every day
		// regardless made the same person nag daily even with yesterday's
		// ask still open (finding, milestone 2 review). Authoring enough
		// gated templates for storm to meaningfully outdraw calm is tracked
		// separately (CLAUDE.md's content-depth backlog), not fixed here.
		return false
	}
	return true
}

// templateThreadOpen reports whether an earlier arrival from template id is
// still open (unread or read): see templateEligible.
func (r *Run) templateThreadOpen(id string) bool {
	for i := range r.Inbox {
		if r.Inbox[i].Template == id && (r.Inbox[i].State == MsgUnread || r.Inbox[i].State == MsgRead) {
			return true
		}
	}
	return false
}

// segmentWeight is a template's weight, scaled by its channel's weight for
// the player's segment (0 if the channel doesn't list this segment at all,
// which keeps a channel off the phone until something on it, per §4.2, is
// dealt to arrive there in the first place — a channel with no weights table
// at all, e.g. one a test wired without content, is never filtered out).
func (r *Run) segmentWeight(m *MessageTemplate) float64 {
	w := m.Weight
	if r.Content == nil {
		return w
	}
	ch, ok := r.Content.Channels[m.Channel]
	if !ok || len(ch.Weights) == 0 {
		return w
	}
	return w * ch.Weights[r.Player.Segment]
}

// weightedSampleNoReplace draws up to n distinct indices from weights,
// proportionally, without replacement (§4.6's "dealt by weight").
func (r *Run) weightedSampleNoReplace(weights []float64, n int) []int {
	remaining := append([]float64(nil), weights...)
	idxMap := make([]int, len(weights))
	for i := range idxMap {
		idxMap[i] = i
	}
	var out []int
	for len(out) < n && len(remaining) > 0 {
		pick := r.Pick(remaining)
		out = append(out, idxMap[pick])
		remaining = append(remaining[:pick], remaining[pick+1:]...)
		idxMap = append(idxMap[:pick], idxMap[pick+1:]...)
	}
	return out
}

// dealDay flips heat and deals the day's ambient arrivals at dawn (§4.6).
func (r *Run) dealDay() {
	if r.Heat == "" {
		r.Heat = "calm"
	}
	if r.Heat == "storm" {
		if r.Roll(DefaultTuning.StormToCalm) {
			r.Heat = "calm"
		}
	} else if r.Roll(DefaultTuning.CalmToStorm) {
		r.Heat = "storm"
	}
	if r.Content == nil {
		return
	}
	n := r.Between(4, 7)
	if r.Heat == "storm" {
		n = r.Between(10, 16)
	}

	var pool []MessageTemplate
	var weights []float64
	for _, m := range r.Content.Messages {
		if !r.templateEligible(&m) {
			continue
		}
		w := r.segmentWeight(&m)
		if w <= 0 {
			continue
		}
		pool = append(pool, m)
		weights = append(weights, w)
	}
	if len(pool) == 0 {
		return
	}
	if n > len(pool) {
		n = len(pool)
	}
	idxs := r.weightedSampleNoReplace(weights, n)

	poolCall, poolWalkin := -1, -1
	hasCall, hasWalkin := false, false
	for i, m := range pool {
		if m.Channel == "call" && poolCall < 0 {
			poolCall = i
		}
		if m.Channel == "walkin" && poolWalkin < 0 {
			poolWalkin = i
		}
	}
	for _, i := range idxs {
		if pool[i].Channel == "call" {
			hasCall = true
		}
		if pool[i].Channel == "walkin" {
			hasWalkin = true
		}
	}
	// "When both a call and a walk-in are eligible, at least one of each is
	// dealt, by swapping the last draws" (§4.6): into a slot that isn't
	// already a call or a walk-in, so forcing one type never silently
	// displaces a naturally-drawn other (finding: overwriting a fixed last
	// slot could clobber a walk-in that happened to land there while only a
	// call was missing).
	safeSlot := func() int {
		for i := len(idxs) - 1; i >= 0; i-- {
			ch := pool[idxs[i]].Channel
			if ch != "call" && ch != "walkin" {
				return i
			}
		}
		return len(idxs) - 1
	}
	if poolCall >= 0 && !hasCall && len(idxs) > 0 {
		idxs[safeSlot()] = poolCall
	}
	if poolWalkin >= 0 && !hasWalkin && len(idxs) > 0 {
		idxs[safeSlot()] = poolWalkin
	}
	for _, i := range idxs {
		r.dealTemplate(&pool[i], r.dayActiveMinute(pool[i].Role))
	}
}

// dayActiveMinute picks an arrival minute today, inside role's active hours
// (default 7am-10pm for a labelled sender or an unknown role).
func (r *Run) dayActiveMinute(role string) int64 {
	from, to := int64(7), int64(22)
	if role != "" && r.Content != nil {
		if a, ok := r.Content.Archetypes[role]; ok && a.ActiveTo > a.ActiveFrom {
			from, to = a.ActiveFrom, a.ActiveTo
		}
	}
	clockMin := r.Between(int(from*60), int(to*60)-1)
	dayStart := int64(r.CurrentDay) * 1440
	return dayStart + (int64(clockMin)-360+1440)%1440
}

// DealOpeningHand seeds a fresh run with 3-4 arrivals due at or shortly
// after the start minute, so the first screen isn't empty until the next
// dawn (finding: Start never dealt anything, since dealDay only runs at
// dawn). Same template pool, eligibility and weighting as dealDay's own
// daily deal; only the timing differs, since there's no whole day ahead to
// spread them across the way an ordinary dawn does. Exported: the game
// layer calls it once, right after NewRun, before Content is even wired up
// for ordinary ticking.
func (r *Run) DealOpeningHand() {
	if r.Content == nil {
		return
	}
	var pool []MessageTemplate
	var weights []float64
	for _, m := range r.Content.Messages {
		if !r.templateEligible(&m) {
			continue
		}
		w := r.segmentWeight(&m)
		if w <= 0 {
			continue
		}
		pool = append(pool, m)
		weights = append(weights, w)
	}
	if len(pool) == 0 {
		return
	}
	n := r.Between(3, 4)
	if n > len(pool) {
		n = len(pool)
	}
	for _, i := range r.weightedSampleNoReplace(weights, n) {
		// Within the first few in-game hours of the start minute, not
		// spread across the whole day the way dayActiveMinute would.
		r.dealTemplate(&pool[i], r.CurrentMin+int64(r.Between(5, 180)))
	}
}

// dealTemplate schedules one dealt template to arrive at atMin, nudged
// forward if that falls outside the sender's active hours (§4.5's "a rung
// that would fall outside them moves to the next start" applies just the
// same to a freshly dealt arrival).
func (r *Run) dealTemplate(tmpl *MessageTemplate, atMin int64) {
	msg := Message{Channel: tmpl.Channel, Subject: tmpl.Subject, Text: tmpl.Text, Grind: tmpl.Grind,
		Blocking: tmpl.Blocking, Stress: tmpl.Stress, Template: tmpl.ID, Ladder: tmpl.Ladder, Rung: -1,
		OnExpireBranch: tmpl.OnExpire}
	if tmpl.Role != "" {
		// Deferred to arriveMessage: the sender must not exist (and so must
		// not appear in KnownNPCs or the narrator's PEOPLE) until the
		// message actually lands, not from the moment it's merely dealt at
		// dawn (finding, milestone 2 review).
		msg.Role = tmpl.Role
	} else {
		msg.Sender = tmpl.Sender
	}
	msg.Thread = r.newThread()
	if tmpl.Question != "" {
		msg.Ask = &Ask{Question: tmpl.Question, Accept: tmpl.Accept, Decline: tmpl.Decline, WorkMin: tmpl.WorkMin}
	}
	if tmpl.DueDays > 0 {
		dueClock := tmpl.DueAtMin
		if dueClock == 0 {
			dueClock = 18 * 60
		}
		msg.DueAt = int64(r.CurrentDay+tmpl.DueDays)*1440 + (dueClock-360+1440)%1440
	}
	msg.IgnoreAfterMin = tmpl.IgnoreAfterMin
	if msg.IgnoreAfterMin == 0 {
		msg.IgnoreAfterMin = DefaultTuning.DefaultIgnoreAfterMin
	}
	r.schedulePendingMessage(r.activeMinuteOnOrAfter(atMin, &msg), msg)
}

// arriveMessage lands a scheduled message at t (§4.3). A call is missed at
// once if the founder is away or asleep. A walk-in is missed at once only if
// away; asleep, the visitor instead comes back at the wake minute (this
// rearms the same arrival rather than piling up a second one). Present,
// either rings/waits for its window, which the ordinary expiry sweep closes
// out if nobody answers.
func (r *Run) arriveMessage(t int64, away bool, msg Message) {
	if msg.Channel == "walkin" && r.Body.AsleepUntil != 0 {
		r.schedulePendingMessage(r.Body.AsleepUntil, msg)
		return
	}
	if msg.Role != "" && msg.From == "" {
		// Resolve (or create) the sender now, the moment they actually
		// arrive, never before (see Message.Role).
		msg.From = r.findOrCreateArchNPC(msg.Role).ID
		msg.Role = ""
	}
	msg.At = t
	msg.State = MsgUnread
	if msg.Channel == "call" || msg.Channel == "walkin" {
		if msg.Ask == nil {
			msg.Ask = defaultRingAsk(msg.Channel)
		}
		ring := r.ringMinutes(DefaultTuning.CallRingSeconds)
		if msg.Channel == "walkin" {
			ring = r.ringMinutes(DefaultTuning.WalkinRingSeconds)
		}
		msg.UntilMin = t + ring
		if away || (msg.Channel == "call" && r.Body.AsleepUntil != 0) {
			msg.State = MsgMissed
			r.Inbox = append(r.Inbox, msg)
			i := len(r.Inbox) - 1
			r.Missed = append(r.Missed, MissedThing{Day: r.CurrentDay, What: missedLabel(&r.Inbox[i])})
			r.advanceLadder(i, t, false)
			return
		}
	}
	r.Inbox = append(r.Inbox, msg)
}

// advanceLadder applies the rung Run.Inbox[i] belongs to's on_ignore (if it
// was itself a rung, not the seed message) and schedules the next one, after
// its after_min, halved if the message had been read (§4.5).
func (r *Run) advanceLadder(i int, t int64, wasRead bool) {
	m := &r.Inbox[i]
	if m.Ladder == "" || r.Content == nil {
		return
	}
	ld, ok := r.Content.Ladders[m.Ladder]
	if !ok {
		return
	}
	if m.Rung >= 0 && m.Rung < len(ld.Rungs) {
		for _, d := range resolveDeltas(ld.Rungs[m.Rung].OnIgnore, m.From) {
			_ = r.applyDelta(d, Source{Kind: "engine"})
		}
	}
	next := m.Rung + 1
	if next >= len(ld.Rungs) {
		return
	}
	rung := ld.Rungs[next]
	after := rung.AfterMin
	if wasRead {
		after /= 2
	}
	r.scheduleRung(t+after, m, next)
}

// scheduleRung queues ladder rung idx of prev's thread.
func (r *Run) scheduleRung(dueMin int64, prev *Message, idx int) {
	ld, ok := r.Content.Ladders[prev.Ladder]
	if !ok || idx >= len(ld.Rungs) {
		return
	}
	rung := ld.Rungs[idx]
	msg := Message{Channel: rung.Channel, From: prev.From, Sender: prev.Sender, Role: prev.Role, Thread: prev.Thread,
		Subject: rung.Subject, Text: rung.Text, Ladder: prev.Ladder, Rung: idx,
		IgnoreAfterMin: DefaultTuning.DefaultIgnoreAfterMin}
	if rung.Question != "" {
		msg.Ask = &Ask{Question: rung.Question, Accept: rung.Accept, Decline: rung.Decline, WorkMin: rung.WorkMin}
	}
	at := dueMin
	if r.Content != nil {
		at = r.activeMinuteOnOrAfter(dueMin, prev)
	}
	r.schedulePendingMessage(at, msg)
}

// activeMinuteOnOrAfter nudges t forward to fall inside the sender's
// archetype's active hours if it doesn't already (§4.5: "A rung that would
// fall outside them moves to the next start"). The sender may not have an
// NPC yet (Message.Role: not resolved until arrival), so this reads the
// archetype straight off Role first, falling back to an already-resolved
// From only once one exists.
func (r *Run) activeMinuteOnOrAfter(t int64, m *Message) int64 {
	archetype := m.Role
	if archetype == "" {
		if npc := r.findNPCByID(m.From); npc != nil {
			archetype = npc.Archetype
		}
	}
	if archetype == "" {
		return t
	}
	a, ok := r.Content.Archetypes[archetype]
	if !ok || a.ActiveTo <= a.ActiveFrom {
		return t
	}
	from := ((a.ActiveFrom*60-360)%1440 + 1440) % 1440
	to := ((a.ActiveTo*60-360)%1440 + 1440) % 1440
	mod := ((t % 1440) + 1440) % 1440
	if from < to {
		if mod >= from && mod < to {
			return t
		}
		if mod < from {
			return t - mod + from
		}
		return t - mod + 1440 + from
	}
	// Wraps midnight: active unless inside the [to,from) gap.
	if mod >= from || mod < to {
		return t
	}
	return t - mod + from
}

// startManagerLadder is the manager ladder's own trigger (§4.5): not a
// message expiring, but startup work done in office hours getting noticed.
// It never stacks a second thread while one is still open.
func (r *Run) startManagerLadder(t int64) {
	if r.Content == nil {
		return
	}
	ld, ok := r.Content.Ladders["manager"]
	if !ok || len(ld.Rungs) == 0 {
		return
	}
	for i := range r.Inbox {
		m := &r.Inbox[i]
		if m.Ladder == "manager" && (m.State == MsgUnread || m.State == MsgRead) {
			return
		}
	}
	for _, p := range r.Pending {
		// Also check what's scheduled but hasn't arrived yet (the trigger's
		// own delay can span more than one hourly check), or two manager
		// threads could start moments apart (finding).
		if !p.Fired && p.Msg != nil && p.Msg.Ladder == "manager" {
			return
		}
	}
	// The manager NPC isn't created here: that would put "Your manager" in
	// KnownNPCs and the narrator's PEOPLE the moment this hidden p=0.05 roll
	// succeeds, minutes before the call itself — deferred to arriveMessage,
	// same as a dealt template's sender (finding, milestone 2 review).
	seed := Message{Role: "manager", Thread: r.newThread(), Rung: -1, Ladder: "manager"}
	delay := int64(r.Between(int(DefaultTuning.ManagerDelayLoMin), int(DefaultTuning.ManagerDelayHiMin)))
	r.scheduleRung(t+delay, &seed, 0)
}

// expireDue closes out any open ask or ambient message whose window has
// passed (§4.5's Expiry): a stated deadline, the template's default ignore
// window, or a ringing call/waiting visitor's own window. Each expiry
// records one MissedThing; a template's on_expire branch rolls; a ladder's
// current rung's on_ignore applies and the next rung is scheduled.
func (r *Run) expireDue(t int64) {
	for i := range r.Inbox {
		m := &r.Inbox[i]
		if m.State != MsgUnread && m.State != MsgRead {
			continue
		}
		deadline := m.expireAt()
		if deadline <= 0 || t < deadline {
			continue
		}
		wasRead := m.State == MsgRead
		m.State = MsgMissed
		r.Missed = append(r.Missed, MissedThing{Day: r.CurrentDay, What: missedLabel(m)})
		if m.Ask != nil && m.OnExpireBranch != "" {
			var outs []Outcome
			if m.OnExpireBranch == "accept" {
				outs = m.Ask.Accept
			} else {
				outs = m.Ask.Decline
			}
			var res Result
			for _, d := range resolveDeltas(pickDeltas(r, outs, &res), m.From) {
				_ = r.applyDelta(d, Source{Kind: "engine"})
			}
		}
		r.advanceLadder(i, t, wasRead)
	}
}

// theFirst runs on the calendar's 1st (docs/GAME_SCREEN.md §4.6, replacing
// the every-30-days rule): the salary SMS while the job still pays, and the
// month's declared obligations as debit SMS.
func (r *Run) theFirst(rep *DayReport) {
	if r.dateAt(r.CurrentMin).Day() != 1 {
		return
	}
	if (r.Job.Status == "employed" || r.Job.Status == "on_notice") && r.Player.MonthlySalary > 0 {
		r.World.Money += r.Player.MonthlySalary
		r.pushMessage(Message{Channel: "sms", Sender: "Bank", At: r.CurrentMin,
			Text: "Credited: ₹" + Rupees(r.Player.MonthlySalary)})
	}
	for _, o := range r.Player.MonthlyObligations {
		r.World.Money -= o.Amount
		rep.Bills += o.Amount
		r.pushMessage(Message{Channel: "sms", Sender: "Bank", At: r.CurrentMin,
			Text: fmt.Sprintf("Debited: ₹%s (%s)", Rupees(o.Amount), o.Label)})
	}
	if rep.Bills > 0 {
		r.Log = append(r.Log, LogEntry{Day: r.CurrentDay, Kind: "system",
			Text: fmt.Sprintf("Month-end. Obligations went out: ₹%d.", rep.Bills)})
	}
}

// ledgerCard is dawn's summary of the day just gone (§6, "The ledger (Papers,
// Please)"): no score, just a count of what went unanswered. Money in/out,
// hours slept and work by phase are a fuller day-card than milestone 2 has
// state for (phases arrive in milestone 4); left for then.
func (r *Run) ledgerCard(day int) {
	missed := 0
	for _, m := range r.Missed {
		if m.Day == day {
			missed++
		}
	}
	r.Log = append(r.Log, LogEntry{Day: day, Kind: "ledger",
		Text: fmt.Sprintf("Day %d: %d thing%s missed.", day, missed, plural(missed))})
}

// scheduleProposedMessage validates and schedules one of the narrator's own
// proposed arrivals (§4.4's "who can ask", §12's `messages`). Apply calls
// this only for an LLM source. The three rejections §14's test list names:
// an unknown sender, a question missing a branch, and a channel that
// doesn't reach that relation.
func (r *Run) scheduleProposedMessage(mp MessageProposal) error {
	name := strings.TrimSpace(mp.From)
	if name == "" {
		return fmt.Errorf("no sender")
	}
	npc := r.findNPC(name)
	if npc == nil {
		return fmt.Errorf("%q is a stranger nobody has contacted", name)
	}
	if mp.Question != "" && (len(mp.Accept) == 0 || len(mp.Decline) == 0) {
		return fmt.Errorf("an ask needs both accept and decline")
	}
	if r.Content != nil {
		if ch, ok := r.Content.Channels[mp.Channel]; ok && len(ch.Relations) > 0 && !ch.Relations[npc.Relation] {
			return fmt.Errorf("%s doesn't reach a %s", mp.Channel, npc.Relation)
		}
	}
	inMin := mp.InMin
	if floor := r.replyFloor(npc); inMin < floor {
		inMin = floor
	}
	if inMin < 1 {
		inMin = 1
	}
	const maxInMin = 14 * 1440
	if inMin > maxInMin {
		inMin = maxInMin
	}
	msg := Message{Channel: mp.Channel, From: npc.ID, Thread: r.newThread(),
		Subject: mp.Subject, Text: mp.Text, IgnoreAfterMin: DefaultTuning.DefaultIgnoreAfterMin,
		// Source "llm": this ask's own Accept/Decline are the narrator's
		// deltas, not content's, so resolving them must still run as the
		// LLM (the exit guard and the income cap; see resolveAsk).
		Source: "llm"}
	if mp.Question != "" {
		msg.Ask = &Ask{Question: mp.Question, Accept: mp.Accept, Decline: mp.Decline, WorkMin: mp.WorkMin}
	}
	r.schedulePendingMessage(r.CurrentMin+inMin, msg)
	return nil
}

// replyFloor is the archetype's own reply_min lower bound (§4.4: "the answer
// lands no sooner than reply_min"); a sane default when there's no content
// wired (an older test, say) or the NPC has none.
func (r *Run) replyFloor(npc *NPC) int64 {
	if r.Content != nil && npc.Archetype != "" {
		if a, ok := r.Content.Archetypes[npc.Archetype]; ok && a.ReplyMinLo > 0 {
			return a.ReplyMinLo
		}
	}
	return 20
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
