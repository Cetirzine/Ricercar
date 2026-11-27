package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The CLI drivers follow SieveSci's CLIAgentProvider (flags from each CLI's own --help: claude
// 2.1.x, codex-cli 0.163, agy 1.5.x, gemini 0.64) with one difference: here each CLI keeps its own
// tools (shell, files, web) inside its own sandbox, because computational verification needs them,
// and every tool step is logged with a receipt.

func cliArgs(req Request, mcpConfig string) []string {
	m, effort := req.Ref.Model, req.Ref.Effort
	if m == "default" {
		m = ""
	}
	switch req.Ref.Kernel {
	case ClaudeCode:
		a := []string{"-p", req.Prompt, "--output-format", "stream-json", "--verbose", "--include-partial-messages",
			"--append-system-prompt", req.System}
		if req.NoTools {
			a = append(a, "--tools", "", "--strict-mcp-config")
		} else {
			a = append(a, "--permission-mode", "acceptEdits",
				"--allowedTools", "Bash", "Read", "Write", "Edit", "Glob", "Grep", "WebSearch", "WebFetch", "NotebookEdit", "mcp__ricercar")
		}
		for _, d := range req.ReadRoots {
			a = append(a, "--add-dir", d)
		}
		if mcpConfig != "" {
			a = append(a, "--mcp-config", mcpConfig)
		}
		if req.Resume != "" {
			a = append(a, "--resume", req.Resume)
		}
		if m != "" {
			a = append(a, "--model", m)
		}
		if effort != "" {
			a = append(a, "--effort", effort)
		}
		return a
	case Codex:
		a := []string{"exec"}
		if req.Resume != "" {
			a = append(a, "resume", req.Resume)
		}
		sandbox := "workspace-write"
		if req.NoTools {
			sandbox = "read-only"
			for _, f := range []string{"shell_tool", "unified_exec", "apps", "browser_use", "computer_use"} {
				a = append(a, "--disable", f)
			}
		}
		a = append(a, "--json", "--skip-git-repo-check", "-s", sandbox)
		if req.Cwd != "" && req.Resume == "" {
			a = append(a, "-C", req.Cwd)
		}
		for _, d := range req.WriteRoots {
			a = append(a, "--add-dir", d)
		}
		if m != "" {
			a = append(a, "-m", m)
		}
		if effort != "" {
			a = append(a, "-c", fmt.Sprintf("model_reasoning_effort=%q", effort))
		}
		a = append(a, "-c", `web_search="live"`)
		a = append(a, codexMCP(req.MCP)...)
		prompt := req.Prompt
		if req.Resume == "" {
			prompt = "<instructions>\n" + req.System + "\n</instructions>\n\n" + req.Prompt
		}
		return append(a, prompt)
	case Antigravity:
		prompt := req.Prompt
		if req.Resume == "" {
			prompt = "<instructions>\n" + req.System + "\n</instructions>\n\n" + req.Prompt
		}
		mode := "accept-edits"
		if req.NoTools {
			mode = "plan"
		}
		a := []string{"-p", prompt, "--output-format", "stream-json", "--print-timeout", "0",
			"--mode", mode, "--dangerously-skip-permissions", "--sandbox", "--disable-slash-commands"}
		for _, d := range req.ReadRoots {
			a = append(a, "--add-dir", d)
		}
		if req.Resume != "" {
			a = append(a, "--conversation", req.Resume)
		}
		if m != "" {
			a = append(a, "--model", m)
		}
		if effort != "" {
			a = append(a, "--effort", effort)
		}
		return a
	default: // gemini-cli
		prompt := req.Prompt
		if req.Resume == "" {
			prompt = "<instructions>\n" + req.System + "\n</instructions>\n\n" + req.Prompt
		}
		a := []string{"-p", prompt, "-o", "stream-json", "--approval-mode", "auto_edit"}
		if req.Resume != "" {
			a = append(a, "--resume", req.Resume)
		}
		if m != "" {
			a = append(a, "-m", m)
		}
		return a
	}
}

func codexMCP(cmd []string) []string {
	if len(cmd) == 0 {
		return nil
	}
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	args := make([]string, 0, len(cmd)-1)
	for _, a := range cmd[1:] {
		args = append(args, q(a))
	}
	return []string{"-c", "mcp_servers.ricercar.command=" + q(cmd[0]), "-c", "mcp_servers.ricercar.args=[" + strings.Join(args, ",") + "]",
		"-c", `mcp_servers.ricercar.default_tools_approval_mode="approve"`, "-c", "mcp_servers.ricercar.tool_timeout_sec=600"}
}

func claudeMCPConfig(dir string, cmd []string) string {
	if len(cmd) == 0 {
		return ""
	}
	cfg := map[string]any{"mcpServers": map[string]any{"ricercar": map[string]any{"type": "stdio", "command": cmd[0], "args": cmd[1:]}}}
	b, _ := json.Marshal(cfg)
	p := filepath.Join(dir, ".ricercar-mcp.json")
	if os.WriteFile(p, b, 0o600) != nil {
		return ""
	}
	return p
}

func runCLI(ctx context.Context, req Request, emit func(Event)) (*Result, error) {
	exe := Executable(req.Ref.Kernel)
	if exe == "" {
		return nil, fmt.Errorf("%s is not installed (or not on PATH)", req.Ref.Kernel)
	}
	mcp := ""
	if req.Ref.Kernel == ClaudeCode && req.Cwd != "" {
		mcp = claudeMCPConfig(req.Cwd, req.MCP)
	}
	cmd := exec.CommandContext(ctx, exe, cliArgs(req, mcp)...)
	cmd.Dir = req.Cwd
	cmd.Env = os.Environ()
	if req.Ref.Kernel == GeminiCLI {
		cmd.Env = append(cmd.Env, "GEMINI_CLI_TRUST_WORKSPACE=true")
	}
	for k, v := range req.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.WaitDelay = 5 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitWriter{w: &stderr, n: 16 << 10}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	acc := &accumulator{kernel: req.Ref.Kernel, emit: emit}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		acc.consume(sc.Bytes())
	}
	werr := cmd.Wait()
	acc.end()
	res := &Result{Text: strings.TrimSpace(acc.text), SessionID: acc.session, Usage: acc.usage, RateLimit: acc.rateLimit}
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return res, fmt.Errorf("%s timed out after %s", req.Ref.Kernel, req.Timeout)
		}
		return res, ctx.Err()
	}
	// A CLI that reports an error (is_error, turn.failed, a failed status) failed the turn, even if
	// it also printed the error as its "reply".
	if acc.err != "" {
		return res, explain(req.Ref.Kernel, acc.err)
	}
	if werr != nil && res.Text == "" {
		msg := strings.TrimSpace(stderr.String())
		if acc.err != "" {
			msg = acc.err
		}
		return res, explain(req.Ref.Kernel, fmt.Sprintf("%v: %s", werr, truncate(msg, 1200)))
	}
	if res.Text == "" {
		return res, fmt.Errorf("%s finished without a reply", req.Ref.Kernel)
	}
	return res, nil
}

// explain words the known CLI failures plainly, with the way out (as SieveSci does).
func explain(kernel, raw string) error {
	switch {
	case strings.Contains(raw, "User location is not supported"):
		return fmt.Errorf("Antigravity refuses this network location (User location is not supported). Use another kernel or network. %s", truncate(raw, 300))
	case strings.Contains(raw, "IneligibleTierError"):
		return fmt.Errorf("Google no longer serves personal accounts through Gemini CLI; use Antigravity or a Gemini API key. %s", truncate(raw, 300))
	case kernel == Codex && strings.Contains(raw, "not supported"):
		return fmt.Errorf("your ChatGPT account cannot use this model in Codex; pick another from the model list. %s", truncate(raw, 300))
	case strings.Contains(strings.ToLower(raw), "not logged in") || strings.Contains(raw, "/login") || strings.Contains(raw, "authenticate"):
		return fmt.Errorf("%s is not signed in: run it once in a terminal to sign in. %s", kernel, truncate(raw, 300))
	}
	return errors.New(raw)
}

type limitWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if room := l.n - l.w.Len(); room > 0 {
		if len(p) > room {
			l.w.Write(p[:room])
		} else {
			l.w.Write(p)
		}
	}
	return len(p), nil
}

// accumulator is a tolerant NDJSON parser for the four CLIs; unknown events are ignored, so CLI
// upgrades that add events do not break the driver.
type accumulator struct {
	kernel    string
	emit      func(Event)
	text      string
	session   string
	usage     Usage
	err       string
	rateLimit string
	partial   bool
	pending   string
	raw       strings.Builder
	sawEvents bool
}

type jmap = map[string]any

func s(m jmap, k string) string {
	v, _ := m[k].(string)
	return v
}
func o(m jmap, k string) jmap {
	v, _ := m[k].(map[string]any)
	return v
}
func arr(m jmap, k string) []any {
	v, _ := m[k].([]any)
	return v
}
func n(m jmap, keys ...string) int {
	for _, k := range keys {
		if f, ok := m[k].(float64); ok {
			return int(f)
		}
	}
	return 0
}
func compact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (a *accumulator) addText(t string) {
	if t == "" {
		return
	}
	a.text += t
	a.emit(Event{Kind: "text", Text: t})
}

func (a *accumulator) tool(name string, input any) {
	a.emit(Event{Kind: "tool", Tool: name, Input: truncate(compact(input), 400)})
}

func (a *accumulator) consume(line []byte) {
	var j jmap
	if json.Unmarshal(line, &j) != nil {
		if a.kernel == Antigravity {
			a.raw.Write(line)
			a.raw.WriteByte('\n')
		}
		return
	}
	switch a.kernel {
	case ClaudeCode:
		a.claude(j)
	case Codex:
		a.codex(j)
	case Antigravity:
		a.agy(j)
	default:
		a.gemini(j)
	}
}

func (a *accumulator) claude(j jmap) {
	switch s(j, "type") {
	case "system":
		if a.session == "" {
			a.session = s(j, "session_id")
		}
	case "stream_event":
		if j["parent_tool_use_id"] != nil {
			return // subagent internals
		}
		e := o(j, "event")
		if s(e, "type") == "content_block_delta" {
			d := o(e, "delta")
			switch s(d, "type") {
			case "text_delta":
				a.partial = true
				a.addText(s(d, "text"))
			case "thinking_delta":
				a.emit(Event{Kind: "thinking", Text: s(d, "thinking")})
			}
		}
	case "assistant":
		for _, b := range arr(o(j, "message"), "content") {
			bm, _ := b.(map[string]any)
			switch s(bm, "type") {
			case "tool_use":
				a.tool(s(bm, "name"), bm["input"])
			case "text":
				if !a.partial {
					a.addText(s(bm, "text"))
				}
			}
		}
		a.partial = false
	case "user":
		for _, b := range arr(o(j, "message"), "content") {
			bm, _ := b.(map[string]any)
			if s(bm, "type") == "tool_result" {
				isErr, _ := bm["is_error"].(bool)
				a.emit(Event{Kind: "tool_done", Text: truncate(fmt.Sprint(bm["content"]), 600), IsError: isErr})
			}
		}
	case "rate_limit_event":
		a.rateLimit = compact(j["rate_limit_info"])
	case "result":
		if id := s(j, "session_id"); id != "" {
			a.session = id
		}
		if r := s(j, "result"); r != "" && strings.TrimSpace(a.text) == "" {
			a.text = r
		}
		if b, _ := j["is_error"].(bool); b {
			a.err = s(j, "result")
			if a.err == "" {
				a.err = "Claude Code reported an error"
			}
		}
		if u := o(j, "usage"); u != nil {
			a.usage = Usage{Input: n(u, "input_tokens"), Output: n(u, "output_tokens"), CacheRead: n(u, "cache_read_input_tokens"), CacheWrite: n(u, "cache_creation_input_tokens")}
			a.emit(Event{Kind: "usage", Usage: &a.usage})
		}
	}
}

func (a *accumulator) codex(j jmap) {
	switch s(j, "type") {
	case "thread.started":
		a.session = s(j, "thread_id")
	case "item.started", "item.completed":
		it := o(j, "item")
		done := s(j, "type") == "item.completed"
		switch s(it, "type") {
		case "agent_message":
			if done {
				if a.text != "" {
					a.addText("\n\n")
				}
				a.addText(s(it, "text"))
			}
		case "reasoning":
			if done {
				a.emit(Event{Kind: "thinking", Text: s(it, "text")})
			}
		case "command_execution":
			if done {
				a.emit(Event{Kind: "tool_done", Tool: "shell", Input: truncate(s(it, "command"), 300), Text: truncate(s(it, "aggregated_output"), 600), IsError: n(it, "exit_code") != 0})
			} else {
				a.tool("shell", s(it, "command"))
			}
		case "file_change":
			if done {
				var paths []string
				for _, c := range arr(it, "changes") {
					if cm, ok := c.(map[string]any); ok {
						paths = append(paths, s(cm, "path"))
					}
				}
				a.tool("edit", strings.Join(paths, ", "))
			}
		case "web_search":
			if done {
				a.tool("web_search", s(it, "query"))
			}
		case "mcp_tool_call":
			if !done {
				a.tool(s(it, "server")+"."+s(it, "tool"), it["arguments"])
			}
		}
	case "turn.completed":
		u := o(j, "usage")
		cached := n(u, "cached_input_tokens")
		a.usage = Usage{Input: max(0, n(u, "input_tokens")-cached), Output: n(u, "output_tokens"), CacheRead: cached}
		a.emit(Event{Kind: "usage", Usage: &a.usage})
	case "turn.failed":
		a.err = s(o(j, "error"), "message")
		if a.err == "" {
			a.err = "codex turn failed"
		}
	case "error":
		a.err = s(j, "message")
	}
}

func (a *accumulator) agy(j jmap) {
	event := s(j, "event")
	if event == "" {
		a.raw.WriteString(compact(j) + "\n")
		return
	}
	a.sawEvents = true
	switch event {
	case "init":
		if id := s(j, "conversation_id"); id != "" {
			a.session = id
		}
	case "step_update":
		st := o(j, "step_update")
		switch s(st, "step_type") {
		case "agent_response":
			t := s(st, "text_delta")
			if strings.HasPrefix(strings.TrimSpace(t), `{"toolAction"`) {
				return // agy's finish step narrating itself
			}
			a.addText(t)
		case "tool":
			name := s(st, "tool_name")
			if name == "finish" {
				return
			}
			switch s(st, "state") {
			case "ACTIVE":
				a.tool(name, o(o(st, "tool_info"), "parameters"))
			case "ERROR":
				a.emit(Event{Kind: "tool_done", Tool: name, IsError: true, Text: s(o(o(st, "tool_info"), "error"), "message")})
			}
		}
	case "result":
		a.envelope(o(j, "result"))
	}
}

func (a *accumulator) envelope(j jmap) {
	if j == nil {
		return
	}
	if id := s(j, "conversation_id"); id != "" {
		a.session = id
	}
	status := strings.ToUpper(s(j, "status"))
	resp := s(j, "response")
	if resp == "" {
		resp = s(o(j, "response"), "text")
	}
	if status != "" && status != "SUCCESS" && status != "OK" && status != "COMPLETED" {
		a.err = resp
		if a.err == "" {
			a.err = "Antigravity CLI status " + status
		}
	}
	if u := o(j, "usage"); u != nil {
		cached := n(u, "cache_read_tokens", "cached_tokens", "cachedTokens", "cached_input_tokens")
		a.usage = Usage{Input: max(0, n(u, "input_tokens", "inputTokens", "prompt_tokens")-cached), Output: n(u, "output_tokens", "outputTokens", "completion_tokens"), CacheRead: cached}
		a.emit(Event{Kind: "usage", Usage: &a.usage})
	}
	if strings.TrimSpace(a.text) == "" && resp != "" {
		a.pending = resp
	}
}

func (a *accumulator) gemini(j jmap) {
	switch s(j, "type") {
	case "init":
		a.session = s(j, "session_id")
	case "message":
		if s(j, "role") == "assistant" {
			a.addText(s(j, "content"))
		}
	case "tool_use":
		a.tool(s(j, "tool_name"), j["parameters"])
	case "tool_result":
		a.emit(Event{Kind: "tool_done", Text: truncate(s(j, "output"), 600), IsError: s(j, "status") == "error"})
	case "result":
		st := o(j, "stats")
		a.usage = Usage{Input: n(st, "input_tokens", "input"), Output: n(st, "output_tokens"), CacheRead: n(st, "cached")}
		if s(j, "status") == "error" {
			a.err = s(o(j, "error"), "message")
		}
	case "error":
		a.err = s(j, "message")
	}
}

func (a *accumulator) end() {
	if a.kernel != Antigravity {
		return
	}
	if !a.sawEvents {
		body := strings.TrimSpace(a.raw.String())
		var j jmap
		if json.Unmarshal([]byte(body), &j) == nil {
			a.envelope(j)
		}
	}
	if strings.TrimSpace(a.text) == "" && a.pending != "" {
		a.addText(a.pending)
	}
}
