package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClaude writes an executable shell script named "claude" that stands
// in for the real CLI: it records its argv (NUL-separated, so an embedded
// newline in the system prompt can't be mistaken for an argument
// boundary) to $HOME/argv.log, its cwd to $HOME/cwd.log, copies the file
// named by a --system-prompt-file argument (if any) to
// $HOME/systemprompt.log, then runs extra (raw shell, for a test's own
// behaviour) before printing stdout and exiting with exitCode. It puts the
// script first on PATH and points HOME at a fresh temp dir, both via
// t.Setenv so they are restored after the test.
func fakeClaude(t *testing.T, stdout string, exitCode int, extra string) (home string) {
	t.Helper()
	binDir := t.TempDir()
	home = t.TempDir()
	script := "#!/bin/sh\n" +
		"printf '%s\\0' \"$@\" > \"$HOME/argv.log\"\n" +
		"pwd > \"$HOME/cwd.log\"\n" +
		"env > \"$HOME/env.log\"\n" +
		"prev=\"\"\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$prev\" = \"--system-prompt-file\" ]; then cat \"$a\" > \"$HOME/systemprompt.log\"; fi\n" +
		"  prev=\"$a\"\n" +
		"done\n" +
		extra + "\n" +
		"printf '%s' '" + strings.ReplaceAll(stdout, "'", "'\\''") + "'\n" +
		"exit " + fmt.Sprint(exitCode) + "\n"
	p := filepath.Join(binDir, "claude")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return home
}

func readArgv(t *testing.T, home string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "argv.log"))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.TrimSuffix(string(data), "\x00")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}

func hasFlagValue(args []string, flag, value string) bool {
	for i, a := range args {
		if a == flag && i+1 < len(args) && args[i+1] == value {
			return true
		}
	}
	return false
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

// TestClaudeCodeArgv is the flag-by-flag contract: every disabling flag
// this package settled on (see claudecode.go's comments for why each one,
// and the report for the live check that --tools "" actually blocks a
// tool call) must be present, --mcp-config and --bare must never be, and
// the game's system prompt must replace Claude Code's default.
func TestClaudeCodeArgv(t *testing.T) {
	home := fakeClaude(t, `{"is_error":false,"result":"{\"narration\":\"ok\"}"}`, 0, "")
	c := &ClaudeCode{}
	resp, err := c.Complete(context.Background(), Request{Messages: []Message{
		{Role: "system", Content: "SYSTEM PROMPT TEXT"},
		{Role: "user", Content: "hello"},
	}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Content != `{"narration":"ok"}` {
		t.Fatalf("content = %q", resp.Content)
	}

	args := readArgv(t, home)
	for _, want := range []struct{ flag, value string }{
		{"--tools", ""},
		{"--permission-mode", "dontAsk"},
		{"--permission-prompts", "none"},
		{"--setting-sources", ""},
		{"--system-prompt", "SYSTEM PROMPT TEXT"},
		{"--output-format", "json"},
	} {
		if !hasFlagValue(args, want.flag, want.value) {
			t.Errorf("argv missing %s %q; got %v", want.flag, want.value, args)
		}
	}
	for _, want := range []string{"--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence", "-p"} {
		if !hasFlag(args, want) {
			t.Errorf("argv missing %s; got %v", want, args)
		}
	}
	if hasFlag(args, "--mcp-config") {
		t.Error("must never pass --mcp-config: with --strict-mcp-config it would name servers to allow instead of naming none")
	}
	if hasFlag(args, "--bare") {
		t.Error("must never pass --bare: its own help text says OAuth/keychain are never read under it, breaking subscription login")
	}
	if hasFlag(args, "--system-prompt-file") {
		t.Error("a short system prompt should go inline (--system-prompt), not to a file")
	}

	cwdData, err := os.ReadFile(filepath.Join(home, "cwd.log"))
	if err != nil {
		t.Fatal(err)
	}
	cwd := strings.TrimSpace(string(cwdData))
	if !strings.Contains(cwd, "founder-sim-claude-code-") {
		t.Errorf("cwd = %q, want a fresh founder-sim-claude-code-* temp dir", cwd)
	}
	if _, err := os.Stat(cwd); !os.IsNotExist(err) {
		t.Errorf("cwd %q should have been removed once Complete returned; stat err = %v", cwd, err)
	}
}

// TestClaudeCodeSubprocessDoesNotInheritServerSecrets: claudecode.go builds
// cmd.Env from scratch (PATH and HOME only) rather than inheriting
// os.Environ(), so the server's own secrets never reach the subprocess —
// FOUNDER_SIM_MASTER_KEY and FOUNDER_SIM_LLM_API_KEY would otherwise leak
// to a process billed to someone else's machine, and ANTHROPIC_API_KEY
// would quietly move billing off the operator's OAuth login. This is the
// test that fails if a later edit widens cmd.Env (finding).
func TestClaudeCodeSubprocessDoesNotInheritServerSecrets(t *testing.T) {
	t.Setenv("FOUNDER_SIM_MASTER_KEY", "secret-master-key")
	t.Setenv("FOUNDER_SIM_LLM_API_KEY", "secret-litellm-key")
	t.Setenv("ANTHROPIC_API_KEY", "secret-anthropic-key")
	home := fakeClaude(t, `{"is_error":false,"result":"ok"}`, 0, "")
	c := &ClaudeCode{}
	if _, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	env, err := os.ReadFile(filepath.Join(home, "env.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-master-key", "secret-litellm-key", "secret-anthropic-key"} {
		if strings.Contains(string(env), secret) {
			t.Errorf("subprocess env leaked a server secret %q:\n%s", secret, env)
		}
	}
}

// TestClaudeCodeLongSystemPromptGoesToFile: past systemPromptInlineLimit,
// the system prompt is written to a temp file and passed via
// --system-prompt-file instead of inline, per the task's ask.
func TestClaudeCodeLongSystemPromptGoesToFile(t *testing.T) {
	home := fakeClaude(t, `{"is_error":false,"result":"ok"}`, 0, "")
	c := &ClaudeCode{}
	long := strings.Repeat("x", systemPromptInlineLimit+10)
	if _, err := c.Complete(context.Background(), Request{Messages: []Message{
		{Role: "system", Content: long},
		{Role: "user", Content: "hi"},
	}}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	args := readArgv(t, home)
	if !hasFlag(args, "--system-prompt-file") {
		t.Fatalf("expected --system-prompt-file in argv, got %v", args)
	}
	if hasFlag(args, "--system-prompt") {
		t.Error("must not also pass --system-prompt when using the file form")
	}
	// The fake script copied the named file's content before Complete's
	// own cleanup removed the temp dir it lived in.
	data, err := os.ReadFile(filepath.Join(home, "systemprompt.log"))
	if err != nil {
		t.Fatalf("reading captured system prompt file: %v", err)
	}
	if string(data) != long {
		t.Error("system prompt file content did not match what was sent")
	}
}

// TestFlattenMessagesCarriesARepairRetry: the narrator's one repair retry
// (Turn, in turn.go) sends system + user + assistant + user. Only the
// first system message becomes --system-prompt; everything else must
// still reach the model, in order, with role markers, since `claude -p`
// takes one prompt, not a chat array.
func TestFlattenMessagesCarriesARepairRetry(t *testing.T) {
	system, prompt := flattenMessages([]Message{
		{Role: "system", Content: "RULES"},
		{Role: "user", Content: "first ask"},
		{Role: "assistant", Content: "bad json"},
		{Role: "user", Content: "fix it"},
	})
	if system != "RULES" {
		t.Fatalf("system = %q", system)
	}
	wantOrder := []string{"first ask", "bad json", "fix it"}
	last := -1
	for _, w := range wantOrder {
		i := strings.Index(prompt, w)
		if i < 0 {
			t.Fatalf("prompt missing %q; got:\n%s", w, prompt)
		}
		if i < last {
			t.Fatalf("prompt out of order at %q; got:\n%s", w, prompt)
		}
		last = i
	}
	if strings.Contains(prompt, "RULES") {
		t.Error("system content leaked into the flattened prompt as well as --system-prompt")
	}
}

func TestClaudeCodeIsErrorTrueIsAnError(t *testing.T) {
	fakeClaude(t, `{"is_error":true,"result":"policy refusal: no thanks"}`, 0, "")
	c := &ClaudeCode{}
	_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "policy refusal") {
		t.Fatalf("expected is_error to surface as a Go error naming it, got %v", err)
	}
}

func TestClaudeCodeNonZeroExitIsAnError(t *testing.T) {
	fakeClaude(t, "", 3, "echo 'boom on stderr' 1>&2")
	c := &ClaudeCode{}
	_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "boom on stderr") {
		t.Fatalf("expected the non-zero exit's stderr in the error, got %v", err)
	}
}

func TestClaudeCodeGarbageStdoutIsAnError(t *testing.T) {
	fakeClaude(t, "not json at all", 0, "")
	c := &ClaudeCode{}
	_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "non-JSON") {
		t.Fatalf("expected a non-JSON-output error, got %v", err)
	}
}

func TestClaudeCodeEmptyResultIsAnError(t *testing.T) {
	fakeClaude(t, `{"is_error":false,"result":""}`, 0, "")
	c := &ClaudeCode{}
	_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "empty result") {
		t.Fatalf("expected an empty-result error, got %v", err)
	}
}

// TestClaudeCodeTimeoutKillsWholeProcessGroup: a hung claude process (here,
// one that sleeps 30s and has already forked a background child) must be
// killed, group and all, once FOUNDER_SIM_LLM_TIMEOUT elapses — not just
// its direct child, or the background grandchild would be an orphan left
// running after Complete has already returned an error.
func TestClaudeCodeTimeoutKillsWholeProcessGroup(t *testing.T) {
	home := fakeClaude(t, `{"is_error":false,"result":"unused"}`, 0,
		"( sleep 1; : > \"$HOME/child-finished\" ) &\nsleep 30")
	t.Setenv("FOUNDER_SIM_LLM_TIMEOUT", "120ms")
	c := &ClaudeCode{}
	start := time.Now()
	_, err := c.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("timeout took %s, should return promptly after the deadline", d)
	}
	// Wait well past the background child's own 1s sleep. If the process
	// group was actually killed, it never reaches the `:> child-finished`.
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(home, "child-finished")); !os.IsNotExist(err) {
		t.Fatal("the backgrounded child survived the timeout: only the parent was killed, not its process group")
	}
}

func TestNewClaudeCodeRefusedWithoutOptIn(t *testing.T) {
	t.Setenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS", "")
	if _, err := NewClaudeCode(Config{BaseURL: "claude-code://"}); err == nil || !strings.Contains(err.Error(), "FOUNDER_SIM_ALLOW_LOCAL_AGENTS") {
		t.Fatalf("expected a refusal naming the opt-in env var, got %v", err)
	}
}

func TestNewClaudeCodeModelFromURLOrConfig(t *testing.T) {
	t.Setenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS", "1")
	c, err := NewClaudeCode(Config{BaseURL: "claude-code://haiku"})
	if err != nil || c.Model != "haiku" {
		t.Fatalf("model from the URL: %v, %+v", err, c)
	}
	c, err = NewClaudeCode(Config{BaseURL: "claude-code://", Model: "sonnet"})
	if err != nil || c.Model != "sonnet" {
		t.Fatalf("model from Config.Model: %v, %+v", err, c)
	}
	if _, err := NewClaudeCode(Config{BaseURL: "http://example.com"}); err == nil {
		t.Fatal("expected an error for a non claude-code:// base URL")
	}
}

// TestProbeClaudeCodeChecksOptInNotHTTP: Probe must not POST to
// "claude-code:///chat/completions" (client.go's Probe used to always do
// this via NewOpenAICompat, so it would report failure even when the
// setup works fine at play time). It should check the same opt-in guard
// the real call hits instead (finding).
func TestProbeClaudeCodeChecksOptInNotHTTP(t *testing.T) {
	t.Setenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS", "")
	if _, err := Probe(context.Background(), Config{BaseURL: "claude-code://", Model: "sonnet"}); err == nil || !strings.Contains(err.Error(), "FOUNDER_SIM_ALLOW_LOCAL_AGENTS") {
		t.Fatalf("expected the opt-in refusal, got %v", err)
	}
	t.Setenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS", "1")
	if _, err := Probe(context.Background(), Config{BaseURL: "claude-code://", Model: "sonnet"}); err != nil {
		t.Fatalf("expected no error once opted in (no HTTP call attempted), got %v", err)
	}
}

// ---------- fallback chain (internal/llm/fallback.go) ----------

func chatServer(t *testing.T, content string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, content)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestBuildClientPlayerFailsDefaultAnswers(t *testing.T) {
	def := chatServer(t, "from default")
	// Nothing listens on loopback port 1: the player's client fails fast.
	client := BuildClient(Config{BaseURL: "http://127.0.0.1:1", Model: "x"}, Config{BaseURL: def.URL, Model: "y"}, false)
	var logs []string
	client.(*Fallback).Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }

	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Content != "from default" {
		t.Fatalf("content = %q", resp.Content)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "player:") || !strings.Contains(joined, "failed") {
		t.Errorf("expected the player client's failure logged; got:\n%s", joined)
	}
	if !strings.Contains(joined, "default:") || !strings.Contains(joined, "answered") {
		t.Errorf("expected the default answering (after the player failed) logged; got:\n%s", joined)
	}
}

func TestBuildClientNoPlayerModelUsesDefaultDirectly(t *testing.T) {
	def := chatServer(t, "default only")
	client := BuildClient(Config{}, Config{BaseURL: def.URL, Model: "y"}, false)
	fb := client.(*Fallback)
	if len(fb.entries) != 1 {
		t.Fatalf("an unconfigured player should not even be attempted; got %d entries: %+v", len(fb.entries), fb.entries)
	}
	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil || resp.Content != "default only" {
		t.Fatalf("Complete = %q, %v", resp.Content, err)
	}
}

func TestBuildClientFakeFallbackWhenNoDefaultConfigured(t *testing.T) {
	client := BuildClient(Config{}, Config{}, true)
	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "Founder's action: rest"}}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Model != "fake" {
		t.Fatalf("expected the fake model to answer, got model=%q", resp.Model)
	}
}

func TestBuildClientNothingConfiguredIsAnError(t *testing.T) {
	client := BuildClient(Config{}, Config{}, false)
	if _, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}}); err == nil {
		t.Fatal("expected an error when no player model, no server default and no fake fallback are configured")
	}
}

// TestBuildClientSkipsClaudeCodeWithoutOptIn: a player who configures
// claude-code:// on a server that has not set FOUNDER_SIM_ALLOW_LOCAL_AGENTS
// must not break the whole chain — it is logged and skipped, same as any
// other client that fails to build.
func TestBuildClientSkipsClaudeCodeWithoutOptIn(t *testing.T) {
	t.Setenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS", "")
	client := BuildClient(Config{BaseURL: "claude-code://"}, Config{}, true)
	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Model != "fake" {
		t.Fatalf("expected claude-code to be refused/skipped and the fake model to answer, got model=%q", resp.Model)
	}
}

// TestBuildClientNoEntriesReportsSkippedBuildErrors: when nothing could
// even be tried (every configured client refused to build), the caller
// gets the actionable build error instead of the bare "no model
// configured" — build errors never carry network detail (see
// BuildClient), so this one is safe to surface (finding).
func TestBuildClientNoEntriesReportsSkippedBuildErrors(t *testing.T) {
	t.Setenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS", "")
	client := BuildClient(Config{BaseURL: "claude-code://"}, Config{}, false)
	_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "FOUNDER_SIM_ALLOW_LOCAL_AGENTS") {
		t.Fatalf("expected the skipped build error naming the opt-in, got %v", err)
	}
}

// TestFallbackPlayerLastFailureIsShownVerbatim: when the player's own
// entry is the last (and here, only) one to fail, its error is about their
// own endpoint and safe to hand straight back.
func TestFallbackPlayerLastFailureIsShownVerbatim(t *testing.T) {
	client := BuildClient(Config{BaseURL: "http://127.0.0.1:1", Model: "x"}, Config{}, false)
	_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "player:") {
		t.Fatalf("expected the player entry's own error, got %v", err)
	}
}

// TestFallbackDefaultLastFailureIsGeneric: when the server default (or the
// fake model) is the last to fail, the player must not see its error text
// verbatim — that error can carry the server's own LiteLLM endpoint (from
// describeConfig, or from the underlying "Post \"<url>/...\"" HTTP error)
// or up to 500 bytes of local claude-code stderr (finding).
func TestFallbackDefaultLastFailureIsGeneric(t *testing.T) {
	client := BuildClient(
		Config{BaseURL: "http://127.0.0.1:1", Model: "x"},
		Config{BaseURL: "https://litellm.internal:4000", Model: "y"},
		false)
	_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "litellm.internal") {
		t.Fatalf("player-facing error leaked the server default's endpoint: %v", err)
	}
	if err.Error() != "llm: every model failed; the server's model did not answer" {
		t.Fatalf("expected the generic player-safe message, got %v", err)
	}
}

// TestFallbackStopsOnCancelledContext: once the caller has given up, the
// chain must not keep moving down to e.g. the fake model, which ignores a
// cancelled ctx entirely at its default zero Delay and would otherwise
// return a "successful" answer for a request nobody is waiting on (finding).
func TestFallbackStopsOnCancelledContext(t *testing.T) {
	client := BuildClient(Config{}, Config{}, true) // entries: [fake] only
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Complete(ctx, Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
