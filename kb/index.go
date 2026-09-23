package kb

import (
	"math"
	"strings"
	"unicode"
)

// Tokenize lowercases s, splits on anything that isn't a letter or digit,
// and lightly stems plurals/-ing/-ed so a paraphrase ("accountants",
// "filing", "registered") lines up with however the content happens to say
// it. Not a real stemmer (no dictionary, no exceptions) — good enough for a
// corpus of ~100 records, not for a domain of specialised nouns.
func Tokenize(s string) []string {
	var toks []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			toks = append(toks, stem(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur = append(cur, r)
		} else {
			flush()
		}
	}
	flush()
	return toks
}

func stem(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		return w[:len(w)-3] + "y" // agencies -> agency
	case strings.HasSuffix(w, "sses"):
		return w[:len(w)-2] // addresses -> address
	case strings.HasSuffix(w, "ing") && len(w) > 5:
		return w[:len(w)-3] // filing -> fil, registering -> register
	case strings.HasSuffix(w, "ed") && len(w) > 4:
		return w[:len(w)-2] // registered -> register
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && len(w) > 3:
		return w[:len(w)-1] // returns -> return, but business stays business
	default:
		return w
	}
}

// bm25K1/bm25B are the standard Okapi BM25 defaults; no tuning corpus to
// fit them against, so no reason to expose them as knobs.
const (
	bm25K1 = 1.5
	bm25B  = 0.75
)

// BM25 scores a small in-memory corpus of pre-tokenized documents against a
// query. Fine for the content bundle or a run's log (both well under a
// thousand documents); would want a real inverted index and stopwords
// before it scaled further.
type BM25 struct {
	docs   [][]string
	tf     []map[string]int
	df     map[string]int
	avgLen float64
}

// NewBM25 builds an index over docs. Order is preserved: Score's result is
// aligned to this same doc order.
func NewBM25(docs [][]string) *BM25 {
	x := &BM25{docs: docs, tf: make([]map[string]int, len(docs)), df: map[string]int{}}
	total := 0
	for i, d := range docs {
		tf := map[string]int{}
		for _, t := range d {
			tf[t]++
		}
		x.tf[i] = tf
		total += len(d)
		for t := range tf {
			x.df[t]++
		}
	}
	if len(docs) > 0 {
		x.avgLen = float64(total) / float64(len(docs))
	}
	return x
}

// Score returns one BM25 score per document, index-aligned to NewBM25's
// docs. Deterministic: same query, same scores, every call.
func (x *BM25) Score(query []string) []float64 {
	out := make([]float64, len(x.docs))
	if len(x.docs) == 0 {
		return out
	}
	n := float64(len(x.docs))
	for _, term := range query {
		df := x.df[term]
		if df == 0 {
			continue
		}
		idf := math.Log(1 + (n-float64(df)+0.5)/(float64(df)+0.5))
		for i, tf := range x.tf {
			f := float64(tf[term])
			if f == 0 {
				continue
			}
			dl := float64(len(x.docs[i]))
			denom := f + bm25K1*(1-bm25B+bm25B*dl/x.avgLen)
			out[i] += idf * f * (bm25K1 + 1) / denom
		}
	}
	return out
}

// topicBoost is the flat bonus a fact/friction record gets when an alias
// puts its topic/process directly in the query (on top of whatever BM25
// gave it from shared words). graphDecay is how much of a matched record's
// score its 1-hop graph neighbours inherit.
const (
	topicBoost = 3.0
	graphDecay = 0.4
)

// searchIndex is the in-memory retrieval index built once over a Bundle:
// BM25 corpora per record kind, aliases.jsonl for query expansion, and a
// 1-hop link graph over fields the content already carries (fact.used_by,
// scene.kb_topics, friction.process). No vector store: Bundle.Index stays
// reserved for precomputed embeddings (see its doc comment for when those
// would earn their place); at this corpus size BM25 + the graph already
// resolves the paraphrases that matter (see index_test.go).
type searchIndex struct {
	factBM  *BM25
	sceneBM *BM25
	fricBM  *BM25

	aliasByToken map[string]Alias
	aliasPhrase  []phraseAlias

	factToScenes map[int][]int // fact idx -> scene idx, via fact.used_by
	sceneToFacts map[int][]int // scene idx -> fact idx, via scene.kb_topics == fact.topic
	fricToFacts  map[int][]int // friction idx -> fact idx, via process-name word overlap
	fricToScenes map[int][]int // friction idx -> scene idx, via process-name word overlap
}

type phraseAlias struct {
	phrase string // lowercased, matched as a substring of the query
	Alias
}

func factDoc(f Fact) []string {
	return Tokenize(f.Claim + " " + f.Topic + " " + strings.Join(f.Tags, " "))
}

func sceneDoc(s Scene) []string {
	return Tokenize(s.Title + " " + s.Situation + " " + strings.Join(s.Options, " ") + " " + s.Truth + " " + strings.Join(s.Topics, " "))
}

func fricDoc(f Friction) []string {
	return Tokenize(strings.ReplaceAll(f.Process, "_", " ") + " " + f.WhatHappens)
}

func buildIndex(b *Bundle) *searchIndex {
	idx := &searchIndex{
		aliasByToken: map[string]Alias{},
		factToScenes: map[int][]int{},
		sceneToFacts: map[int][]int{},
		fricToFacts:  map[int][]int{},
		fricToScenes: map[int][]int{},
	}

	factDocs := make([][]string, len(b.Facts))
	for i, f := range b.Facts {
		factDocs[i] = factDoc(f)
	}
	idx.factBM = NewBM25(factDocs)

	sceneDocs := make([][]string, len(b.Scenes))
	for i, s := range b.Scenes {
		sceneDocs[i] = sceneDoc(s)
	}
	idx.sceneBM = NewBM25(sceneDocs)

	fricDocs := make([][]string, len(b.Friction))
	for i, f := range b.Friction {
		fricDocs[i] = fricDoc(f)
	}
	idx.fricBM = NewBM25(fricDocs)

	for _, a := range b.Aliases {
		if toks := Tokenize(a.Term); len(toks) == 1 {
			idx.aliasByToken[toks[0]] = a
		} else if term := strings.ToLower(strings.TrimSpace(a.Term)); term != "" {
			idx.aliasPhrase = append(idx.aliasPhrase, phraseAlias{phrase: term, Alias: a})
		}
	}

	// fact.used_by -> scene
	sceneIdx := map[string]int{}
	for i, s := range b.Scenes {
		sceneIdx[s.ID] = i
	}
	for fi, f := range b.Facts {
		for _, sid := range f.UsedBy {
			if si, ok := sceneIdx[sid]; ok {
				idx.factToScenes[fi] = append(idx.factToScenes[fi], si)
			}
		}
	}

	// scene.kb_topics -> facts of that topic
	factsByTopic := map[string][]int{}
	for fi, f := range b.Facts {
		factsByTopic[strings.ToLower(f.Topic)] = append(factsByTopic[strings.ToLower(f.Topic)], fi)
	}
	for si, s := range b.Scenes {
		for _, t := range s.Topics {
			idx.sceneToFacts[si] = append(idx.sceneToFacts[si], factsByTopic[strings.ToLower(t)]...)
		}
	}

	// friction.process -> facts/scenes that mention it: any shared word
	// (length >= 3, so "gst"/"kyc" count but "any"/"the" don't) between the
	// process name and the record's own tokens.
	// ponytail: length filter instead of a real stopword list; a graph
	// edge is a decayed bonus on top of BM25, not the ranking itself, so a
	// stray edge from a generic word costs little. Add a stopword list if
	// a specific process ever over-links in practice.
	for pi, f := range b.Friction {
		var toks []string
		for _, t := range Tokenize(strings.ReplaceAll(f.Process, "_", " ")) {
			if len(t) >= 3 {
				toks = append(toks, t)
			}
		}
		if len(toks) == 0 {
			continue
		}
		for fi, doc := range factDocs {
			if shareToken(toks, doc) {
				idx.fricToFacts[pi] = append(idx.fricToFacts[pi], fi)
			}
		}
		for si, doc := range sceneDocs {
			if shareToken(toks, doc) {
				idx.fricToScenes[pi] = append(idx.fricToScenes[pi], si)
			}
		}
	}

	return idx
}

func shareToken(want, have []string) bool {
	set := map[string]bool{}
	for _, t := range have {
		set[t] = true
	}
	for _, t := range want {
		if set[t] {
			return true
		}
	}
	return false
}

// expand tokenizes query and adds whatever aliases.jsonl says its words
// mean: more BM25 query tokens (from matched topics), the topic set itself
// (for the exact-topic boost), and any hinted friction processes.
func (idx *searchIndex) expand(query string) (tokens []string, topics, procs map[string]bool) {
	base := Tokenize(query)
	tokens = append([]string{}, base...)
	topics = map[string]bool{}
	procs = map[string]bool{}

	apply := func(a Alias) {
		for _, t := range a.Topics {
			topics[strings.ToLower(t)] = true
			tokens = append(tokens, Tokenize(t)...)
		}
		if a.Process != "" {
			procs[strings.ToLower(a.Process)] = true
		}
	}
	for _, t := range base {
		if a, ok := idx.aliasByToken[t]; ok {
			apply(a)
		}
	}
	low := strings.ToLower(query)
	for _, pa := range idx.aliasPhrase {
		if strings.Contains(low, pa.phrase) {
			apply(pa.Alias)
		}
	}
	return
}

// scores returns BM25 + alias-topic-boost scores for facts, scenes and
// friction against query, index-aligned to the Bundle's own slices, plus a
// 1-hop graph contribution added on top (computed from the base scores
// above, so a fact's neighbour's neighbour never contributes — one hop
// only, as specified).
func (idx *searchIndex) scores(b *Bundle, query string) (facts, scenes, friction []float64) {
	qTokens, topics, procs := idx.expand(query)
	facts = idx.factBM.Score(qTokens)
	scenes = idx.sceneBM.Score(qTokens)
	friction = idx.fricBM.Score(qTokens)

	for i, f := range b.Facts {
		if topics[strings.ToLower(f.Topic)] {
			facts[i] += topicBoost
		}
	}
	for i, f := range b.Friction {
		if procs[strings.ToLower(f.Process)] {
			friction[i] += topicBoost
		}
	}

	gf := make([]float64, len(facts))
	gs := make([]float64, len(scenes))
	for fi, s := range facts {
		if s <= 0 {
			continue
		}
		for _, si := range idx.factToScenes[fi] {
			gs[si] += s * graphDecay
		}
	}
	for si, s := range scenes {
		if s <= 0 {
			continue
		}
		for _, fi := range idx.sceneToFacts[si] {
			gf[fi] += s * graphDecay
		}
	}
	for pi, s := range friction {
		if s <= 0 {
			continue
		}
		for _, fi := range idx.fricToFacts[pi] {
			gf[fi] += s * graphDecay
		}
		for _, si := range idx.fricToScenes[pi] {
			gs[si] += s * graphDecay
		}
	}
	for i := range facts {
		facts[i] += gf[i]
	}
	for i := range scenes {
		scenes[i] += gs[i]
	}
	return
}
