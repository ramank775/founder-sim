package kb

import (
	"reflect"
	"testing"

	"github.com/ramank775/founder-sim/engine"
)

// TestParaphraseHitsFacts checks the four paraphrases from the diagnosis
// (plus a couple more) against the real content tree: a query that shares
// no words with the old tagsFor keyword map should still land on the fact
// that word actually explains.
func TestParaphraseHitsFacts(t *testing.T) {
	b, err := Load(ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		query   string
		topFact string // expected #1 result
	}{
		{"speak to an accountant", "annual_compliance_cost"},
		{"set up a current account", "incorporation.bank_account_post_incorporation"},
		{"email three agencies for quotes", "agency_mvp_quote"},
		{"talk to a CA about GST", "annual_compliance_cost"},
	}
	for _, c := range cases {
		facts := b.FactsForQuery(engine.SegmentB2BSaaS, "compliance", c.query, 5)
		if len(facts) == 0 || facts[0].ID != c.topFact {
			var got []string
			for _, f := range facts {
				got = append(got, f.ID)
			}
			t.Errorf("query %q: want top fact %q, got %v", c.query, c.topFact, got)
		}
	}

	// "register the business" and "file returns" don't pin a single #1 as
	// tightly as the cases above (several incorporation/gst facts are all
	// legitimately relevant), so just check the right topic surfaces at all.
	topicCases := []struct {
		query string
		topic string
	}{
		{"register the business", "incorporation"},
		{"file returns", "gst"},
	}
	for _, c := range topicCases {
		facts := b.FactsForQuery(engine.SegmentB2BSaaS, "compliance", c.query, 3)
		if len(facts) == 0 || facts[0].Topic != c.topic {
			t.Errorf("query %q: want top topic %q, got %+v", c.query, c.topic, facts)
		}
	}
}

// TestParaphraseHitsProcesses checks aliases.jsonl drives friction/process
// retrieval the way the old hard-coded processFor did.
func TestParaphraseHitsProcesses(t *testing.T) {
	b, err := Load(ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"set up a current account":        "bank_account",
		"email three agencies for quotes": "agency",
		"register the business":           "company_name_approval",
	}
	for q, want := range cases {
		procs := b.ProcessesFor(q)
		found := false
		for _, p := range procs {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Errorf("ProcessesFor(%q) = %v, want to include %q", q, procs, want)
		}
	}
}

// TestScenesRankByRelevance builds a bundle where the better lexical match
// is not first in file order, and checks it comes back first anyway.
func TestScenesRankByRelevance(t *testing.T) {
	base := &Base{B: Bundle{Scenes: []Scene{
		{ID: "scene.first", Chapter: "ideation", Title: "Unrelated", Situation: "Nothing to do with the query at all."},
		{ID: "scene.second", Chapter: "ideation", Title: "Zorblatt inspection", Situation: "A zorblatt inspector arrives and asks about zorblatt paperwork."},
	}}}
	out := base.ScenesFor(engine.SegmentB2BSaaS, "ideation", "zorblatt inspector", 0)
	if len(out) != 2 || out[0].ID != "scene.second" {
		t.Fatalf("expected scene.second ranked first, got %+v", out)
	}
	// empty query: no ranking signal, falls back to file order.
	out = base.ScenesFor(engine.SegmentB2BSaaS, "ideation", "", 0)
	if len(out) != 2 || out[0].ID != "scene.first" {
		t.Fatalf("expected file order on empty query, got %+v", out)
	}
}

// TestGraphExpansionScenesPullFacts: a scene matched by the query pulls in
// a fact that shares no words with the query at all, only linked through
// scene.kb_topics == fact.topic.
func TestGraphExpansionScenesPullFacts(t *testing.T) {
	base := &Base{B: Bundle{
		Facts: []Fact{
			{ID: "f.linked", Topic: "zorblatt", Claim: "Completely unrelated words: pineapple juice recipe."},
			{ID: "f.unlinked", Topic: "other", Claim: "Also shares nothing with the query."},
		},
		Scenes: []Scene{
			{ID: "scene.match", Chapter: "ideation", Title: "Zorblatt emergency",
				Situation: "The zorblatt inspector shows up and zorblatt paperwork is due.", Topics: []string{"zorblatt"}},
		},
	}}
	out := base.FactsForQuery(engine.SegmentB2BSaaS, "ideation", "zorblatt inspector paperwork", 0)
	if len(out) != 2 || out[0].ID != "f.linked" {
		t.Fatalf("expected f.linked pulled in first via the graph, got %+v", out)
	}
}

// TestGraphExpansionFactsPullScenes: the reverse edge, fact.used_by -> scene.
func TestGraphExpansionFactsPullScenes(t *testing.T) {
	base := &Base{B: Bundle{
		Facts: []Fact{
			{ID: "f.seed", Topic: "anything", Claim: "Distinctive rare token: floopnorb happens rarely.", UsedBy: []string{"scene.linked"}},
		},
		Scenes: []Scene{
			{ID: "scene.decoy", Chapter: "ideation", Title: "Decoy", Situation: "Totally unrelated words here."},
			{ID: "scene.linked", Chapter: "ideation", Title: "Unrelated title", Situation: "Nothing about the token appears here either."},
		},
	}}
	out := base.ScenesFor(engine.SegmentB2BSaaS, "ideation", "floopnorb", 0)
	if len(out) != 2 || out[0].ID != "scene.linked" {
		t.Fatalf("expected scene.linked pulled in first via used_by, got %+v", out)
	}
}

// TestRetrievalIsDeterministic: same query, same order, every time.
func TestRetrievalIsDeterministic(t *testing.T) {
	b, err := Load(ContentDir)
	if err != nil {
		t.Fatal(err)
	}
	var first []string
	for i := 0; i < 5; i++ {
		facts := b.FactsForQuery(engine.SegmentB2BSaaS, "compliance", "speak to an accountant about GST returns", 10)
		ids := make([]string, len(facts))
		for j, f := range facts {
			ids[j] = f.ID
		}
		if i == 0 {
			first = ids
			continue
		}
		if !reflect.DeepEqual(first, ids) {
			t.Fatalf("run %d gave a different order: %v vs %v", i, ids, first)
		}
	}
}

func TestAliasValidation(t *testing.T) {
	b := &Bundle{
		Manifest: Manifest{Name: "x", Version: "1", AsOf: "2026-09"},
		Facts:    []Fact{{ID: "f1", Topic: "gst", Claim: "x", Provenance: "invented"}},
		Friction: []Friction{{ID: "fr1", Process: "gst_registration", WhatHappens: "x", Provenance: "invented"}},
		Aliases: []Alias{
			{Term: "", Topics: []string{"gst"}},               // empty term
			{Term: "unknown-topic", Topics: []string{"nope"}}, // unknown topic
			{Term: "unknown-process", Process: "nope"},        // unknown process
			{Term: "useless"},                                 // neither topic nor process
			{Term: "good", Topics: []string{"gst"}, Process: "gst_registration"},
		},
	}
	errs := Validate(b)
	if len(errs) != 4 {
		t.Fatalf("expected 4 alias errors, got %d: %v", len(errs), errs)
	}
}
