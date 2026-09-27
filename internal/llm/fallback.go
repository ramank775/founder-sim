package llm

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
)

// NewClientFromConfig builds a Client for one Config: Claude Code when
// BaseURL selects it (see IsClaudeCode), OpenAI-compatible HTTP otherwise
// (LiteLLM, Ollama, vLLM, OpenRouter, OpenAI itself, or a player's
// "bridge://" base URL routed through Config.HTTP).
func NewClientFromConfig(cfg Config) (Client, error) {
	if IsClaudeCode(cfg.BaseURL) {
		return NewClaudeCode(cfg)
	}
	return NewOpenAICompat(cfg), nil
}

// fallbackEntry is one named, already-built client in a Fallback's chain.
type fallbackEntry struct {
	name string
	c    Client
}

// Fallback tries a sequence of clients in order, falling through to the
// next on error, and logs which one answered and why the previous one
// failed. Built by BuildClient; a caller does not construct one directly.
type Fallback struct {
	entries []fallbackEntry
	// skipped holds errors from clients that failed to even build (e.g.
	// claude-code:// refused for missing the opt-in) and so never became an
	// entry. These never carry network detail (see BuildClient), unlike a
	// runtime Complete error, so they're safe to hand back to the caller
	// when nothing could be tried at all.
	skipped []error
	// Logf defaults to log.Printf; tests override it to capture the trail
	// without touching the real logger.
	Logf func(format string, args ...any)
}

func (f *Fallback) logf(format string, args ...any) {
	if f.Logf != nil {
		f.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

func (f *Fallback) Complete(ctx context.Context, req Request) (Response, error) {
	if len(f.entries) == 0 {
		if len(f.skipped) > 0 {
			return Response{}, fmt.Errorf("llm: no model configured: %w", errors.Join(f.skipped...))
		}
		return Response{}, errors.New("llm: no model configured (no player model, no server default, and fake fallback is off)")
	}
	var lastErr error
	lastName := ""
	for i, e := range f.entries {
		if err := ctx.Err(); err != nil {
			// Don't keep falling through to e.g. the fake model once the
			// caller has given up: Fake ignores a cancelled ctx with its
			// default zero Delay and would otherwise return a "successful"
			// answer for a request nobody is waiting on any more.
			return Response{}, err
		}
		resp, err := e.c.Complete(ctx, req)
		if err == nil {
			if i > 0 {
				f.logf("llm: %s answered, after %s failed: %v", e.name, f.entries[i-1].name, lastErr)
			}
			return resp, nil
		}
		f.logf("llm: %s failed: %v", e.name, err)
		lastErr, lastName = err, e.name
	}
	// The full trail, including the server default's endpoint or a local
	// claude-code stderr, is logged above. What a player gets back must not
	// repeat that: only the player's own entry's error is about something
	// they configured themselves and safe to show verbatim.
	if strings.HasPrefix(lastName, "player:") {
		return Response{}, fmt.Errorf("llm: %s failed: %w", lastName, lastErr)
	}
	return Response{}, errors.New("llm: every model failed; the server's model did not answer")
}

// BuildClient assembles the fallback chain: the player's own configured
// model first — skipped entirely when the player configured nothing at
// all, so "no model configured" goes straight to the server default rather
// than failing on an empty base URL first — then the server default (if
// set), then, only when fakeFallback is true, the fake model. A client that
// fails to even build (e.g. a claude-code:// player model on a server that
// has not set FOUNDER_SIM_ALLOW_LOCAL_AGENTS=1) is logged and left out of
// the chain rather than included as a guaranteed failure.
func BuildClient(playerCfg, defaultCfg Config, fakeFallback bool) Client {
	f := &Fallback{}
	if playerCfg.BaseURL != "" || playerCfg.Model != "" {
		if c, err := NewClientFromConfig(playerCfg); err != nil {
			log.Printf("llm: player model unavailable, skipping: %v", err)
			f.skipped = append(f.skipped, err)
		} else {
			f.entries = append(f.entries, fallbackEntry{"player:" + describeConfig(playerCfg), c})
		}
	}
	if defaultCfg.BaseURL != "" {
		if c, err := NewClientFromConfig(defaultCfg); err != nil {
			log.Printf("llm: server default model unavailable, skipping: %v", err)
			f.skipped = append(f.skipped, err)
		} else {
			f.entries = append(f.entries, fallbackEntry{"default:" + describeConfig(defaultCfg), c})
		}
	}
	if fakeFallback {
		f.entries = append(f.entries, fallbackEntry{"fake", &Fake{}})
	}
	return f
}

func describeConfig(cfg Config) string {
	if cfg.Model != "" {
		return cfg.BaseURL + " (" + cfg.Model + ")"
	}
	return cfg.BaseURL
}
