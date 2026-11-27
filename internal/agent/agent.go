// Package agent runs one agent turn on a kernel: a vendor CLI driven headless (Claude Code,
// Codex, Antigravity, Gemini CLI — subscription plans, their own agent loops and caching), or the
// native kernel, an agent loop of our own over an API (after OpenCode's tool loop and DeepSeek
// Harness's steering, compaction and repeat-tool guard).
package agent

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Kernel ids.
const (
	ClaudeCode  = "claude-code"
	Codex       = "codex"
	Antigravity = "antigravity"
	GeminiCLI   = "gemini-cli"
)

// CLIKernels are the vendor CLIs, in the order they are offered.
var CLIKernels = []string{ClaudeCode, Codex, Antigravity, GeminiCLI}

// Ref names a model on a kernel, written "kernel/model" (the model may itself contain slashes).
type Ref struct {
	Kernel string `json:"kernel"`
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

func ParseRef(s string) Ref {
	k, m, _ := strings.Cut(strings.TrimSpace(s), "/")
	return Ref{Kernel: k, Model: m}
}

func (r Ref) String() string { return r.Kernel + "/" + r.Model }

func IsCLI(kernel string) bool {
	for _, k := range CLIKernels {
		if k == kernel {
			return true
		}
	}
	return false
}

// Request is one agent turn.
type Request struct {
	Ref    Ref
	System string // role instructions
	Prompt string // the assignment
	Cwd    string // the agent's own directory; it may write here
	// Roots it may read (and, for the native kernel, the only places it may write besides Cwd).
	ReadRoots  []string
	WriteRoots []string
	Resume     string // a session id from an earlier turn: continue that conversation
	// MCP is how a CLI starts our stdio tool server (literature search), nil for none.
	MCP     []string
	Timeout time.Duration
	// Inbox delivers steering messages to a running native agent at its next step.
	Inbox <-chan string
	Env   map[string]string
	// NoTools: a decision or a narration, answered from the prompt alone (the CLI's own tools off).
	NoTools bool
}

// Event is something the agent did, for the board and the member's live view.
type Event struct {
	Kind    string `json:"kind"` // text | thinking | tool | tool_done | usage | notice | error
	Text    string `json:"text,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Input   string `json:"input,omitempty"`
	Receipt string `json:"receipt,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
	Usage   *Usage `json:"usage,omitempty"`
}

type Usage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read"`
	CacheWrite int `json:"cache_write"`
}

func (u *Usage) Add(o Usage) {
	u.Input += o.Input
	u.Output += o.Output
	u.CacheRead += o.CacheRead
	u.CacheWrite += o.CacheWrite
}

// Result of a turn.
type Result struct {
	Text      string `json:"text"`
	SessionID string `json:"session_id,omitempty"`
	Usage     Usage  `json:"usage"`
	RateLimit string `json:"rate_limit,omitempty"`
}

// Run runs one turn on the request's kernel.
func Run(ctx context.Context, req Request, emit func(Event)) (*Result, error) {
	if emit == nil {
		emit = func(Event) {}
	}
	if req.Timeout == 0 {
		req.Timeout = 90 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()
	if req.Cwd != "" {
		_ = os.MkdirAll(req.Cwd, 0o755)
	}
	if IsCLI(req.Ref.Kernel) {
		return runCLI(ctx, req, emit)
	}
	return runNative(ctx, req, emit)
}

// ---------- PATH ----------

var pathOnce sync.Once

// FixPATH gives an app started from the Finder or a desktop launcher the PATH of the user's
// login shell, where the CLIs (claude, codex, agy) usually live.
func FixPATH() {
	pathOnce.Do(func() {
		if runtime.GOOS == "windows" {
			return
		}
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/zsh"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, shell, "-ilc", "printf '\\n__PATH__%s' \"$PATH\"").Output()
		extra := []string{}
		if home, e := os.UserHomeDir(); e == nil {
			extra = append(extra, home+"/.local/bin", home+"/.npm-global/bin", home+"/.bun/bin", home+"/.antigravity/bin")
		}
		extra = append(extra, "/opt/homebrew/bin", "/usr/local/bin")
		cur := os.Getenv("PATH")
		if err == nil {
			if i := strings.LastIndex(string(out), "__PATH__"); i >= 0 {
				if p := strings.TrimSpace(string(out[i+8:])); p != "" {
					cur = p + ":" + cur
				}
			}
		}
		seen := map[string]bool{}
		var parts []string
		for _, p := range append(strings.Split(cur, ":"), extra...) {
			if p != "" && !seen[p] {
				seen[p] = true
				parts = append(parts, p)
			}
		}
		_ = os.Setenv("PATH", strings.Join(parts, ":"))
	})
}

// Executable is the CLI binary for a kernel, "" if it is not installed.
func Executable(kernel string) string {
	FixPATH()
	name := map[string]string{ClaudeCode: "claude", Codex: "codex", Antigravity: "agy", GeminiCLI: "gemini"}[kernel]
	if name == "" {
		return ""
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
