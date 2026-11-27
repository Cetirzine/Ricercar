// Package app is the service the front end calls: settings, keys, kernels and models, and the
// runs. The desktop app binds it to its window through MyGo; `ricercar serve` exposes the same
// methods over HTTP for a browser (headless machines, remote work).
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"ricercar/internal/agent"
	"ricercar/internal/science"
	"ricercar/internal/swarm"
)

const Version = "0.1.0"

// KeyStore keeps API keys: the system credential store in the desktop app, a 0600 file otherwise.
type KeyStore interface {
	Get(id string) string
	Set(id, value string) error
}

type Options struct {
	DataDir    string // settings and the editable model catalog
	Keys       KeyStore
	Emit       func(kind string, payload any)
	PickFolder func() (string, error)
	Reveal     func(path string) error
	KeepAwake  func(reason string) func()
	Web        bool // served over HTTP to a browser
}

// Preferences are what the person sets; Settings adds what the app reports.
type Preferences struct {
	swarm.Settings
	Language   string              `json:"language"`   // en | zh
	Appearance string              `json:"appearance"` // system | light | dark
	Providers  []agent.Provider    `json:"providers"`  // custom endpoints
	Search     science.SearchPrefs `json:"search"`
	Proxy      string              `json:"proxy"` // http(s)/socks5 proxy for the app and the CLIs it starts; "" = system
}

// SearchEngineKeys are the engines that take a key of their own (DeepSeek shares the model key).
var SearchEngineKeys = map[string]string{"bocha": "BOCHA_API_KEY", "brave": "BRAVE_API_KEY", "tavily": "TAVILY_API_KEY"}

// Configure applies preferences that live outside the swarm: the model endpoints and their keys,
// the search engines and the proxy. Used by the app and by the `ricercar mcp` subprocess alike.
func Configure(p Preferences, keys KeyStore) {
	get := func(id string) string {
		if keys == nil {
			return ""
		}
		return keys.Get(id)
	}
	agent.Configure(p.Providers, get)
	science.Keys = func(id string) string {
		if env, ok := SearchEngineKeys[id]; ok {
			if k := strings.TrimSpace(get(id)); k != "" {
				return k
			}
			return strings.TrimSpace(os.Getenv(env))
		}
		return agent.Key(id)
	}
	science.SetPrefs(p.Search)
	applyProxy(p.Proxy)
}

// applyProxy routes the app's requests through the proxy and hands it to every CLI it starts.
func applyProxy(proxy string) {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return
	}
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		tr.Proxy = http.ProxyFromEnvironment
		return
	}
	u, err := url.Parse(proxy)
	if err != nil || u.Host == "" {
		return
	}
	tr.Proxy = http.ProxyURL(u)
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
		_ = os.Setenv(k, proxy)
	}
}

// LoadPreferences reads the saved preferences of a data folder (for the MCP subprocess).
func LoadPreferences(dataDir string) Preferences {
	return (&Ricercar{opt: Options{DataDir: dataDir}}).load()
}

type Settings struct {
	Preferences
	Keys        map[string]bool `json:"keys"` // provider id -> a key is saved or in the environment
	CatalogPath string          `json:"catalog_path"`
	DataDir     string          `json:"data_dir"`
}

type Info struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Platform string `json:"platform"`
	Web      bool   `json:"web"`
}

// Event is what the front end receives: a kind and its payload.
type Event struct {
	Kind string `json:"kind"`
	Data any    `json:"data"`
}

// Ricercar is the bound service.
type Ricercar struct {
	opt  Options
	mu   sync.Mutex
	pref Preferences
	hub  *swarm.Hub
}

func New(opt Options) *Ricercar {
	if opt.DataDir == "" {
		d, _ := os.UserConfigDir()
		opt.DataDir = filepath.Join(d, "Ricercar")
	}
	_ = os.MkdirAll(opt.DataDir, 0o755)
	c := &Ricercar{opt: opt}
	c.pref = c.load()
	agent.CatalogPath = filepath.Join(opt.DataDir, "catalog.json")
	if _, err := os.Stat(agent.CatalogPath); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(agent.CatalogPath, agent.DefaultCatalog(), 0o644)
	}
	Configure(c.pref, opt.Keys)
	c.hub = swarm.NewHub(func() swarm.Settings {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.pref.Settings
	}, func(kind string, payload any) {
		if opt.Emit != nil {
			opt.Emit(kind, payload)
		}
	})
	if exe, err := os.Executable(); err == nil {
		c.hub.MCP = []string{exe, "mcp"}
	}
	c.hub.KeepAwake = opt.KeepAwake
	c.hub.RunScheduler()
	return c
}

func (c *Ricercar) settingsFile() string { return filepath.Join(c.opt.DataDir, "settings.json") }

func (c *Ricercar) load() Preferences {
	home, _ := os.UserHomeDir()
	p := Preferences{Settings: swarm.Settings{Workspace: filepath.Join(home, "Ricercar"), Parallel: 4, Priority: "balanced", Narrate: false, Timeout: 90},
		Language: "", Appearance: "system", Search: science.SearchPrefs{Region: "auto"}}
	if b, err := os.ReadFile(c.settingsFile()); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	if p.Parallel <= 0 {
		p.Parallel = 4
	}
	if p.Priority == "" {
		p.Priority = "balanced"
	}
	return p
}

// Info describes the app.
func (c *Ricercar) Info() Info {
	return Info{Name: "Ricercar", Version: Version, Platform: runtime.GOOS, Web: c.opt.Web}
}

// GetSettings returns the preferences and which API keys are present (never their values).
func (c *Ricercar) GetSettings() Settings {
	c.mu.Lock()
	p := c.pref
	c.mu.Unlock()
	keys := map[string]bool{}
	for _, pr := range agent.Providers() {
		keys[pr.ID] = agent.Key(pr.ID) != ""
	}
	for id := range SearchEngineKeys {
		keys[id] = science.Keys(id) != ""
	}
	return Settings{Preferences: p, Keys: keys, CatalogPath: agent.CatalogPath, DataDir: c.opt.DataDir}
}

// SaveSettings replaces the preferences.
func (c *Ricercar) SaveSettings(p Preferences) (Settings, error) {
	if p.Workspace != "" && !filepath.IsAbs(p.Workspace) {
		return Settings{}, errors.New("the workspace must be an absolute path")
	}
	if p.Parallel < 1 || p.Parallel > 32 {
		p.Parallel = 4
	}
	if !slices.Contains([]string{"quality", "balanced", "economy"}, p.Priority) {
		p.Priority = "balanced"
	}
	for i := range p.Providers {
		pr := &p.Providers[i]
		pr.ID = strings.ToLower(strings.TrimSpace(pr.ID))
		if pr.ID == "" || pr.BaseURL == "" || (pr.Protocol != "openai" && pr.Protocol != "anthropic") {
			return Settings{}, fmt.Errorf("a custom endpoint needs an id, a base URL and a protocol (openai or anthropic)")
		}
		if agent.IsCLI(pr.ID) {
			return Settings{}, fmt.Errorf("%s is a CLI kernel id; choose another", pr.ID)
		}
	}
	c.mu.Lock()
	c.pref = p
	b, _ := json.MarshalIndent(p, "", "  ")
	c.mu.Unlock()
	if err := os.WriteFile(c.settingsFile(), b, 0o644); err != nil {
		return Settings{}, err
	}
	Configure(p, c.opt.Keys)
	return c.GetSettings(), nil
}

// SetKey saves (or, with an empty value, removes) a provider's API key.
func (c *Ricercar) SetKey(provider, value string) (Settings, error) {
	if c.opt.Keys == nil {
		return Settings{}, errors.New("no key store is available here; set the environment variable instead")
	}
	if err := c.opt.Keys.Set(provider, strings.TrimSpace(value)); err != nil {
		return Settings{}, err
	}
	return c.GetSettings(), nil
}

// Kernels lists every kernel (CLIs and APIs) and the models it can use now. No tokens are spent.
func (c *Ricercar) Kernels(ctx context.Context, refresh bool) []agent.KernelStatus {
	return agent.Discover(ctx, refresh)
}

// PickWorkspace asks for a folder (desktop only).
func (c *Ricercar) PickWorkspace() (string, error) {
	if c.opt.PickFolder == nil {
		return "", errors.New("type the folder's path: there is no folder dialog in the browser")
	}
	return c.opt.PickFolder()
}

// Reveal shows a file in the Finder / Explorer.
func (c *Ricercar) Reveal(path string) error {
	if c.opt.Reveal == nil {
		return errors.New("not available in the browser")
	}
	return c.opt.Reveal(path)
}

// Runs lists the inquiries of the workspace, newest first.
func (c *Ricercar) Runs() []swarm.Card { return c.hub.List() }

// Create opens a new inquiry and starts its swarm.
func (c *Ricercar) Create(a swarm.CreateArgs) (swarm.Card, error) {
	if strings.TrimSpace(a.Question) == "" {
		return swarm.Card{}, errors.New("write the question first")
	}
	sw, err := c.hub.Create(a)
	if err != nil {
		return swarm.Card{}, err
	}
	for _, card := range c.hub.List() {
		if card.Dir == sw.Dir {
			return card, nil
		}
	}
	return swarm.Card{Dir: sw.Dir, Title: sw.Title}, nil
}

// Snapshot is everything about one run.
func (c *Ricercar) Snapshot(dir string) (*swarm.Snapshot, error) { return c.hub.Snapshot(dir) }

// ReadFile reads a file of a run.
func (c *Ricercar) ReadFile(dir, path string) (string, error) { return c.hub.ReadFile(dir, path) }

func (c *Ricercar) Start(dir string) error          { return c.hub.Start(dir) }
func (c *Ricercar) Pause(dir string) error          { return c.hub.Pause(dir) }
func (c *Ricercar) Stop(dir, reason string) error   { return c.hub.Stop(dir, reason) }
func (c *Ricercar) Post(dir, text, to string) error { return c.hub.Post(dir, text, to) }

// SetConcurrency changes a run's agents-at-once while it works.
func (c *Ricercar) SetConcurrency(dir string, n int) error { return c.hub.SetConcurrency(dir, n) }

// Schedule sets an idle-time start (RFC 3339), or clears it with "".
func (c *Ricercar) Schedule(dir, at string) error { return c.hub.Schedule(dir, at) }

// Export writes the run's report (report.md) and returns its path.
func (c *Ricercar) Export(dir string) (string, error) { return c.hub.Export(dir) }

// SearchReport is what a test search found: the region, the engines in order, and results.
type SearchReport struct {
	Region  string              `json:"region"`
	Engines []string            `json:"engines"`
	Results []science.WebResult `json:"results"`
	Errors  []string            `json:"errors"`
}

// TestSearch runs one search with the current settings, to show which engines answer here.
func (c *Ricercar) TestSearch(ctx context.Context, query string) SearchReport {
	if strings.TrimSpace(query) == "" {
		query = "Schur number S(5) = 160"
	}
	rs, errs := science.WebSearch(ctx, query, 5)
	return SearchReport{Region: science.Region(ctx), Engines: science.Engines(ctx), Results: rs, Errors: errs}
}

// Refinement is a sharper statement of a question, offered before an inquiry begins.
type Refinement struct {
	Question string   `json:"question"`
	Notes    []string `json:"notes"`
	Model    string   `json:"model"`
}

// Refine proposes a precise, self-contained statement of the question (ZCode's prompt enhance):
// quantifiers, definitions, what would count as an answer. It never answers the question.
func (c *Ricercar) Refine(ctx context.Context, question string) (Refinement, error) {
	if strings.TrimSpace(question) == "" {
		return Refinement{}, errors.New("write the question first")
	}
	ref := c.GetSettings().Coordinator
	if ref == "" {
		models := agent.Available(agent.Discover(ctx, false))
		for _, tier := range []string{"frontier", "strong", ""} {
			for _, m := range models {
				if (tier == "" || m.Tier == tier) && !strings.Contains(strings.ToLower(m.Model), "orchestrator") {
					ref = m.Ref
					break
				}
			}
			if ref != "" {
				break
			}
		}
	}
	if ref == "" {
		return Refinement{}, errors.New("no model is available to refine with")
	}
	dir, _ := os.MkdirTemp("", "ricercar-refine-")
	defer os.RemoveAll(dir)
	res, err := agent.Run(ctx, agent.Request{Ref: agent.ParseRef(ref), Cwd: dir, NoTools: true, Timeout: 5 * time.Minute,
		System: "You restate research questions precisely for a team of scientific agents. Never answer or hint at the answer. Keep the asker's language (Chinese stays Chinese).",
		Prompt: "Restate this question so it is precise and self-contained: define the objects and terms, make quantifiers, units, data and constraints explicit, and say what would count as an answer (a proof, a counterexample, a measured effect with uncertainty, a reproduced result, a better score). Keep every intention of the asker; add nothing they did not ask. Then list at most three ambiguities you resolved and how.\n\nQuestion:\n" + question +
			"\n\nAnswer with a ```json block: {\"question\": \"...\", \"notes\": [\"...\"]}"}, nil)
	if err != nil {
		return Refinement{}, err
	}
	ans, err := swarm.ExtractJSON(res.Text)
	if err != nil {
		return Refinement{}, err
	}
	r := Refinement{Model: ref}
	r.Question, _ = ans["question"].(string)
	if l, ok := ans["notes"].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				r.Notes = append(r.Notes, s)
			}
		}
	}
	if strings.TrimSpace(r.Question) == "" {
		return Refinement{}, errors.New("the model returned no refinement")
	}
	return r, nil
}

// FileKeys keeps keys in a 0600 JSON file (headless machines without a credential store).
type FileKeys struct {
	Path string
	mu   sync.Mutex
}

func (f *FileKeys) all() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(f.Path); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (f *FileKeys) Get(id string) string { f.mu.Lock(); defer f.mu.Unlock(); return f.all()[id] }

func (f *FileKeys) Set(id, v string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.all()
	if v == "" {
		delete(m, id)
	} else {
		m[id] = v
	}
	b, _ := json.Marshal(m)
	return os.WriteFile(f.Path, b, 0o600)
}
