package llm

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ramank775/founder-sim/engine"
	"github.com/ramank775/founder-sim/kb"
)

// recentWindow is how many trailing log entries buildTurnPrompt already
// shows in full under RECENT NARRATION; earlierMemory only looks further
// back than this, so EARLIER never repeats it.
const recentWindow = 4

// namedNPCBonus outweighs a topical BM25 hit: once a known NPC is named in
// the action or recent narration, any older line mentioning them belongs in
// EARLIER even if it shares few words with the query.
const namedNPCBonus = 5.0

// earlierMemory finds up to 5 older log lines worth keeping the narrator
// consistent with: a BM25 pass (over everything before recentWindow) using
// the action plus recent narration as the query, boosted for lines naming
// an NPC the current turn also names. Run logs are small (at most a few
// hundred lines for a long run), so this throwaway index is rebuilt every
// turn; nothing here is persisted.
func earlierMemory(r *engine.Run, action string) []string {
	cut := len(r.Log) - recentWindow
	if cut <= 0 {
		return nil
	}
	older := r.Log[:cut]

	docs := make([][]string, len(older))
	for i, e := range older {
		docs[i] = kb.Tokenize(e.Text)
	}
	idx := kb.NewBM25(docs)

	query := kb.Tokenize(action)
	recentText := strings.ToLower(action)
	for _, e := range r.Log[cut:] {
		query = append(query, kb.Tokenize(e.Text)...)
		recentText += " " + strings.ToLower(e.Text)
	}
	named := map[string]bool{}
	for _, npc := range r.NPCs {
		if npc.Name != "" && strings.Contains(recentText, strings.ToLower(npc.Name)) {
			named[strings.ToLower(npc.Name)] = true
		}
	}

	scores := idx.Score(query)
	type hit struct {
		i     int
		score float64
	}
	var hits []hit
	for i, e := range older {
		s := scores[i]
		low := strings.ToLower(e.Text)
		for name := range named {
			if strings.Contains(low, name) {
				s += namedNPCBonus
			}
		}
		if s > 0 {
			hits = append(hits, hit{i, s})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].i > hits[b].i // ties: most recent first, deterministic
	})
	if len(hits) > 5 {
		hits = hits[:5]
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].i < hits[b].i }) // chronological, reads like memory

	out := make([]string, len(hits))
	for j, h := range hits {
		e := older[h.i]
		out[j] = fmt.Sprintf("day %d: %s", e.Day, truncate(e.Text, 200))
	}
	return out
}
