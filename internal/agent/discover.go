package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed catalog.json
var catalogJSON []byte

// CatalogPath, when set and present, overrides the embedded catalog (the user's edited copy).
var CatalogPath string

// Catalog returns the model cards: advice for the coordinator.
func Catalog() map[string]any {
	var c map[string]any
	if CatalogPath != "" {
		if b, err := os.ReadFile(CatalogPath); err == nil && json.Unmarshal(b, &c) == nil {
			return c
		}
	}
	_ = json.Unmarshal(catalogJSON, &c)
	return c
}

// DefaultCatalog is the embedded catalog text (for the user to copy and edit).
func DefaultCatalog() []byte { return catalogJSON }

type ModelOption struct {
	Ref     string   `json:"ref"` // kernel/model
	Kernel  string   `json:"kernel"`
	Model   string   `json:"model"`
	Display string   `json:"display"`
	Family  string   `json:"family,omitempty"`
	Vendor  string   `json:"vendor,omitempty"`
	Tier    string   `json:"tier,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
	Context int      `json:"context,omitempty"`
}

type KernelStatus struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Kind      string        `json:"kind"` // cli | api
	Ready     bool          `json:"ready"`
	Path      string        `json:"path,omitempty"`
	Note      string        `json:"note,omitempty"`
	Models    []ModelOption `json:"models"`
	CheckedAt string        `json:"checked_at"`
}

var kernelNames = map[string]string{ClaudeCode: "Claude Code", Codex: "Codex CLI", Antigravity: "Antigravity CLI", GeminiCLI: "Gemini CLI"}

var (
	discMu    sync.Mutex
	discCache []KernelStatus
	discAt    time.Time
)

// Discover lists every kernel and the models it can use now. No tokens are spent: CLIs are asked
// for their catalogs (agy models, codex debug models) and APIs for their model listings.
func Discover(ctx context.Context, refresh bool) []KernelStatus {
	discMu.Lock()
	if !refresh && discCache != nil && time.Since(discAt) < 10*time.Minute {
		defer discMu.Unlock()
		return discCache
	}
	discMu.Unlock()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var out []KernelStatus
	add := func(k KernelStatus) { mu.Lock(); out = append(out, k); mu.Unlock() }
	for _, k := range CLIKernels {
		wg.Add(1)
		go func(k string) { defer wg.Done(); add(discoverCLI(ctx, k)) }(k)
	}
	for _, p := range Providers() {
		wg.Add(1)
		go func(p Provider) { defer wg.Done(); add(discoverAPI(ctx, p)) }(p)
	}
	wg.Wait()
	order := map[string]int{}
	for i, k := range CLIKernels {
		order[k] = i
	}
	for i, p := range Providers() {
		order[p.ID] = 10 + i
	}
	sort.Slice(out, func(i, j int) bool { return order[out[i].ID] < order[out[j].ID] })
	discMu.Lock()
	discCache, discAt = out, time.Now()
	discMu.Unlock()
	return out
}

// Available flattens the ready kernels' models.
func Available(ks []KernelStatus) []ModelOption {
	var out []ModelOption
	for _, k := range ks {
		if k.Ready {
			out = append(out, k.Models...)
		}
	}
	return out
}

func annotate(m *ModelOption) {
	fams, _ := Catalog()["families"].(map[string]any)
	id := strings.ToLower(m.Model + " " + m.Display)
	for name, f := range fams {
		fm, _ := f.(map[string]any)
		for _, pat := range asStrings(fm["match"]) {
			if strings.Contains(id, strings.ToLower(pat)) {
				m.Family, _ = name, 0
				m.Vendor, _ = fm["vendor"].(string)
				m.Tier, _ = fm["tier"].(string)
				return
			}
		}
	}
}

func asStrings(v any) []string {
	l, _ := v.([]any)
	var out []string
	for _, x := range l {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func discoverCLI(ctx context.Context, kernel string) KernelStatus {
	ks := KernelStatus{ID: kernel, Name: kernelNames[kernel], Kind: "cli", CheckedAt: time.Now().UTC().Format(time.RFC3339), Models: []ModelOption{}}
	exe := Executable(kernel)
	if exe == "" {
		ks.Note = "not installed"
		return ks
	}
	ks.Path = exe
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	addM := func(id, display string, efforts []string) {
		m := ModelOption{Ref: kernel + "/" + id, Kernel: kernel, Model: id, Display: display, Efforts: efforts}
		annotate(&m)
		ks.Models = append(ks.Models, m)
	}
	switch kernel {
	case Antigravity:
		b, err := exec.CommandContext(ctx, exe, "models").CombinedOutput()
		if err != nil {
			ks.Note = "agy models failed: " + truncate(strings.TrimSpace(string(b)), 300)
			return ks
		}
		for _, line := range strings.Split(string(b), "\n") {
			id, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if ok && id != "" && !strings.Contains(id, " ") {
				addM(id, strings.TrimSpace(name), nil)
			}
		}
	case Codex:
		b, err := exec.CommandContext(ctx, exe, "debug", "models").Output()
		if err != nil {
			ks.Note = "codex debug models failed: " + err.Error()
			addM("default", "Codex default", nil)
			break
		}
		var j struct {
			Models []struct {
				Slug       string `json:"slug"`
				Display    string `json:"display_name"`
				Visibility string `json:"visibility"`
				Context    int    `json:"context_window"`
				Levels     []struct {
					Effort string `json:"effort"`
				} `json:"supported_reasoning_levels"`
			} `json:"models"`
		}
		if json.Unmarshal(b, &j) != nil {
			addM("default", "Codex default", nil)
			break
		}
		for _, m := range j.Models {
			if m.Visibility == "hide" || m.Slug == "" {
				continue
			}
			var eff []string
			for _, l := range m.Levels {
				eff = append(eff, l.Effort)
			}
			d := m.Display
			if d == "" {
				d = m.Slug
			}
			addM(m.Slug, d, eff)
			ks.Models[len(ks.Models)-1].Context = m.Context
		}
	default:
		cm, _ := Catalog()["cli_models"].(map[string]any)
		list, _ := cm[kernel].([]any)
		for _, x := range list {
			e, _ := x.(map[string]any)
			id, _ := e["id"].(string)
			d, _ := e["display"].(string)
			eff := []string(nil)
			if kernel == ClaudeCode {
				eff = []string{"low", "medium", "high", "xhigh", "max"}
			}
			addM(id, d, eff)
		}
	}
	ks.Ready = len(ks.Models) > 0
	return ks
}

func discoverAPI(ctx context.Context, p Provider) KernelStatus {
	ks := KernelStatus{ID: p.ID, Name: p.Name, Kind: "api", CheckedAt: time.Now().UTC().Format(time.RFC3339), Models: []ModelOption{}}
	key := Key(p.ID)
	if key == "" && !p.Custom {
		ks.Note = "no API key"
		return ks
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	base := strings.TrimRight(p.BaseURL, "/")
	u := base + "/models"
	if p.Protocol == "anthropic" {
		u = base + "/v1/models?limit=1000"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	if p.Protocol == "anthropic" {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		ks.Note = err.Error()
		return ks
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		ks.Note = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(string(b), 200))
		return ks
	}
	var j struct {
		Data []struct {
			ID      string `json:"id"`
			Display string `json:"display_name"`
			Name    string `json:"name"`
			Context int    `json:"context_length"`
		} `json:"data"`
	}
	_ = json.Unmarshal(b, &j)
	for _, m := range j.Data {
		id := strings.TrimPrefix(m.ID, "models/")
		low := strings.ToLower(id)
		// Skip what cannot chat: embeddings, audio, images, moderation.
		if strings.ContainsAny(low, " ") || strings.Contains(low, "embed") || strings.Contains(low, "tts") || strings.Contains(low, "whisper") ||
			strings.Contains(low, "dall-e") || strings.Contains(low, "image") || strings.Contains(low, "moderation") || strings.Contains(low, "audio") {
			continue
		}
		d := m.Display
		if d == "" {
			d = m.Name
		}
		if d == "" {
			d = id
		}
		mo := ModelOption{Ref: p.ID + "/" + id, Kernel: p.ID, Model: id, Display: d, Context: m.Context}
		annotate(&mo)
		ks.Models = append(ks.Models, mo)
	}
	ks.Ready = len(ks.Models) > 0
	if !ks.Ready {
		ks.Note = "the listing returned no chat models"
	}
	return ks
}
