// founder-sim is the game server.
//
//	founder-sim serve [-addr :8080] [-data ./data] [-content ./content] [-dev]
//
// Players who run a model on their own machine use the separate
// founder-sim-bridge binary (cmd/founder-sim-bridge); the game only ever
// sees "bridge://llm" as their model's base URL.
//
// Environment:
//
//	FOUNDER_SIM_MASTER_KEY   required for serve; encrypts player API keys at rest
//	FOUNDER_SIM_BASE_URL     public URL used in magic links (default http://localhost:8080)
//	FOUNDER_SIM_FAKE_LLM=1   use the built-in fake model (no key needed) for development
//	FOUNDER_SIM_FAKE_LLM_DELAY  fake model sleeps this long before answering (Go duration, e.g. 20s);
//	                            lets the watch's fuse-is-the-wait pacing be seen in dev
//	FOUNDER_SIM_PLUGINS      comma-separated URLs of remote HTTP plugins to register
//	FOUNDER_SIM_LLM_BASE_URL, FOUNDER_SIM_LLM_MODEL, FOUNDER_SIM_LLM_API_KEY
//	                         server default model (an OpenAI-compatible endpoint, e.g. a LiteLLM
//	                         proxy), tried when a player has no model of their own configured, or
//	                         when the player's own model fails
//	FOUNDER_SIM_FAKE_LLM_FALLBACK=1  also fall back to the fake model after the player's and the
//	                                 server default's models both fail (or are unset); default is
//	                                 on in -dev, off otherwise
//	FOUNDER_SIM_ALLOW_LOCAL_AGENTS=1  allow a player's model base URL of "claude-code://" (or
//	                                  "claude-code://<model>") to run the local `claude` CLI
//	                                  headless on THIS machine, billed to whoever it is logged in
//	                                  as here — only for a server you run on your own machine.
//	                                  Requires -addr to be loopback (e.g. 127.0.0.1:8080): every
//	                                  logged-in player can trigger this, not just the operator.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ramank775/founder-sim/bridge"
	"github.com/ramank775/founder-sim/internal/auth"
	"github.com/ramank775/founder-sim/internal/game"
	"github.com/ramank775/founder-sim/internal/llm"
	"github.com/ramank775/founder-sim/internal/store"
	"github.com/ramank775/founder-sim/internal/web"
	"github.com/ramank775/founder-sim/kb"
	"github.com/ramank775/founder-sim/plugin"
	"github.com/ramank775/founder-sim/plugin/httpadapter"
	"github.com/ramank775/founder-sim/plugins/notepad"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		serve(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: founder-sim serve [-addr :8080] [-data ./data] [-content ./content] [-dev]")
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	data := fs.String("data", "./data", "data directory")
	content := fs.String("content", "./content", "content directory, or a bundle compiled by founder-sim-content")
	dev := fs.Bool("dev", false, "dev mode: show magic links and raw model output in the UI")
	_ = fs.Parse(args)

	// FOUNDER_SIM_ALLOW_LOCAL_AGENTS=1 lets any logged-in player run a
	// subprocess billed to whoever `claude` is logged in as on this
	// machine (see claudecode.go). That is only ever safe on loopback: any
	// other -addr is reachable by anyone on the same network, who could
	// then spend the operator's Claude subscription (and the server
	// default's LiteLLM key, for players who leave their model unset).
	if os.Getenv("FOUNDER_SIM_ALLOW_LOCAL_AGENTS") == "1" {
		if ok, err := localAgentsAddrOK(*addr); err != nil {
			log.Fatalf("bad -addr %q: %v", *addr, err)
		} else if !ok {
			log.Fatalf("FOUNDER_SIM_ALLOW_LOCAL_AGENTS=1 requires a loopback -addr (e.g. -addr 127.0.0.1:8080); refusing to listen on %q, which is reachable by anyone on the network", *addr)
		}
	}

	master := os.Getenv("FOUNDER_SIM_MASTER_KEY")
	if master == "" {
		if !*dev {
			log.Fatal("FOUNDER_SIM_MASTER_KEY is required (any string of 16+ chars)")
		}
		master = "dev-only-master-key-not-for-real"
		log.Println("dev: using a fixed master key; do not run like this outside your machine")
	}
	cipher, err := auth.NewCipher(master)
	if err != nil {
		log.Fatal(err)
	}

	st, err := store.OpenFileStore(*data)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	base, err := kb.Load(*content)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("content %s v%s (as of %s, hash %s): %d facts, %d risks, %d friction, %d scenes",
		base.B.Manifest.Name, base.B.Manifest.Version, base.B.Manifest.AsOf, base.B.Hash,
		len(base.B.Facts), len(base.B.Risks), len(base.B.Friction), len(base.B.Scenes))

	reg := plugin.NewRegistry()
	ctx := context.Background()
	// Built-ins. Same interface as remote ones; just no network.
	mustRegister(ctx, reg, notepad.New())
	// Remote plugins from the environment.
	for _, u := range strings.Split(os.Getenv("FOUNDER_SIM_PLUGINS"), ",") {
		if u = strings.TrimSpace(u); u != "" {
			mustRegister(ctx, reg, httpadapter.NewClient(u))
		}
	}
	// Plugin content packs merge into the KB.
	for _, m := range reg.Manifests() {
		if !m.Has(plugin.CapContent) {
			continue
		}
		p, _, _ := reg.Get(m.Name)
		pack, err := p.Content(ctx)
		if err != nil {
			log.Printf("plugin %s content: %v", m.Name, err)
			continue
		}
		base.Merge(pack)
	}

	// Server default + fallback chain: a player's own configured model is
	// tried first, then this default (if FOUNDER_SIM_LLM_BASE_URL/MODEL are
	// set — e.g. Raman's LiteLLM proxy), then, only when fakeFallback is
	// true, the fake model. See internal/llm/fallback.go.
	defaultCfg, err := llm.ConfigFromEnv()
	if err != nil {
		if os.Getenv("FOUNDER_SIM_LLM_BASE_URL") != "" {
			// A base URL was given but ConfigFromEnv still rejected it (e.g.
			// FOUNDER_SIM_LLM_MODEL missing for a non-claude-code endpoint):
			// that is a typo to fix, not a "no default configured" no-op —
			// dropping it silently here left the fallback the operator
			// thought they had never exist (finding).
			log.Fatalf("server default model: %v", err)
		}
		defaultCfg = llm.Config{} // not configured at all; BuildClient just skips it
	}
	fakeFallback := *dev
	if v := os.Getenv("FOUNDER_SIM_FAKE_LLM_FALLBACK"); v != "" {
		fakeFallback = v == "1"
	}
	newClient := func(cfg llm.Config) llm.Client { return llm.BuildClient(cfg, defaultCfg, fakeFallback) }
	if os.Getenv("FOUNDER_SIM_FAKE_LLM") == "1" {
		var fakeDelay time.Duration
		if s := os.Getenv("FOUNDER_SIM_FAKE_LLM_DELAY"); s != "" {
			d, err := time.ParseDuration(s)
			if err != nil {
				log.Fatalf("bad FOUNDER_SIM_FAKE_LLM_DELAY %q: %v", s, err)
			}
			fakeDelay = d
		}
		log.Printf("using the fake model: no real inference (delay=%s)", fakeDelay)
		newClient = func(llm.Config) llm.Client { return &llm.Fake{Delay: fakeDelay} }
	}

	baseURL := os.Getenv("FOUNDER_SIM_BASE_URL")
	if baseURL == "" {
		host, port, err := net.SplitHostPort(*addr)
		if err != nil {
			log.Fatalf("bad -addr %q: %v", *addr, err)
		}
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "localhost"
		}
		baseURL = "http://" + net.JoinHostPort(host, port)
	}
	a := &auth.Auth{Store: st, Sender: auth.LogSender{}, BaseURL: baseURL, DevEcho: *dev}
	g := &game.Service{Store: st, KB: base, Plugins: reg, NewClient: newClient}
	srv, err := web.New(a, g, cipher, bridge.NewHub(), *dev)
	if err != nil {
		log.Fatal(err)
	}

	log.Printf("founder-sim listening on %s (data=%s, plugins=%d, dev=%v)", *addr, *data, len(reg.Manifests()), *dev)
	hs := &http.Server{Addr: *addr, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(hs.ListenAndServe())
}

// localAgentsAddrOK reports whether addr is loopback-only: the one binding
// FOUNDER_SIM_ALLOW_LOCAL_AGENTS=1 may safely be served on.
func localAgentsAddrOK(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, err
	}
	if host == "localhost" {
		return true, nil
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback(), nil
}

func mustRegister(ctx context.Context, reg *plugin.Registry, p plugin.Plugin) {
	m, err := reg.Register(ctx, p)
	if err != nil {
		log.Fatalf("plugin: %v", err)
	}
	log.Printf("plugin %s v%s: %v", m.Name, m.Version, m.Capabilities)
}
