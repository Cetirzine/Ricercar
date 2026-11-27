package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"ricercar/internal/science"
)

// The native kernel: our own agent loop over an API model.
//
//   - Tool loop after OpenCode: the model calls tools until it answers in text.
//   - Receipts after SieveSci: every tool result carries r<n> and the hash of its output.
//   - Pruning after OpenCode: old tool outputs beyond a protected window of recent work are
//     replaced by their receipts (cheap, no model call) before anything is summarized.
//   - Compaction after DeepSeek Harness: near the context limit, older history is condensed into
//     a summary by the model itself.
//   - Repeat-tool guard after DeepSeek Harness: the same call three times in a row gets a reminder.
//   - Steering after DeepSeek Harness: messages sent while the agent works reach it at its next step.

const (
	maxSteps      = 120
	pruneProtect  = 40000 // tokens of recent tool output never pruned (OpenCode PRUNE_PROTECT)
	pruneMinimum  = 20000 // prune only when it frees at least this much (OpenCode PRUNE_MINIMUM)
	compactAt     = 0.80  // compact when the estimate passes this share of the context window
	maxToolOutput = 30000
)

type call struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Args string `json:"args"`
}

type toolResult struct {
	ID      string
	Name    string
	Content string
	Receipt string
	IsError bool
	pruned  bool
}

type msg struct {
	Role    string // user | assistant
	Text    string
	Calls   []call
	Results []toolResult
}

func estimate(msgs []msg, system string) int {
	n := len(system)
	for _, m := range msgs {
		n += len(m.Text)
		for _, c := range m.Calls {
			n += len(c.Args) + 20
		}
		for _, r := range m.Results {
			n += len(r.Content) + 20
		}
	}
	return n / 4
}

// prune replaces tool outputs older than the protected window with their receipts.
func prune(msgs []msg) int {
	// Protect the last two user turns entirely.
	userTurns, protectFrom := 0, len(msgs)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && msgs[i].Text != "" {
			userTurns++
			if userTurns == 2 {
				protectFrom = i
				break
			}
		}
	}
	total, freed := 0, 0
	var victims [][2]int
	for i := protectFrom - 1; i >= 0; i-- {
		for j := range msgs[i].Results {
			r := &msgs[i].Results[j]
			if r.pruned {
				continue
			}
			t := len(r.Content) / 4
			total += t
			if total > pruneProtect {
				victims = append(victims, [2]int{i, j})
				freed += t
			}
		}
	}
	if freed < pruneMinimum {
		return 0
	}
	for _, v := range victims {
		r := &msgs[v[0]].Results[v[1]]
		r.Content = fmt.Sprintf("[output pruned to save context; receipt %s. Call the tool again if you need it.]", r.Receipt)
		r.pruned = true
	}
	return freed
}

type nativeAgent struct {
	req      Request
	prov     Provider
	key      string
	emit     func(Event)
	tools    *toolbox
	usage    Usage
	lastCall string
	repeats  int
}

func runNative(ctx context.Context, req Request, emit func(Event)) (*Result, error) {
	p, ok := provider(req.Ref.Kernel)
	if !ok {
		return nil, fmt.Errorf("unknown kernel %q", req.Ref.Kernel)
	}
	key := Key(p.ID)
	if key == "" && !p.Custom {
		return nil, fmt.Errorf("%s has no API key (set %s or add it in Settings)", p.Name, p.KeyEnv)
	}
	a := &nativeAgent{req: req, prov: p, key: key, emit: emit, tools: newToolbox(req)}
	if !req.NoTools && cannotCallTools(req.Ref) {
		return a.helped(ctx)
	}
	msgs := []msg{{Role: "user", Text: req.Prompt}}
	window := p.Context
	if window == 0 {
		window = 128000
	}
	var final string
	for step := 0; step < maxSteps; step++ {
		// Steering: messages that arrived while the agent worked.
		for drained := false; !drained; {
			select {
			case m, ok := <-req.Inbox:
				if !ok {
					drained = true
					req.Inbox = nil
					break
				}
				msgs = append(msgs, msg{Role: "user", Text: "[message from the coordinator while you work] " + m})
				emit(Event{Kind: "notice", Text: "steering message delivered"})
			default:
				drained = true
			}
		}
		if est := estimate(msgs, req.System); float64(est) > compactAt*float64(window) {
			if freed := prune(msgs); freed > 0 {
				emit(Event{Kind: "notice", Text: fmt.Sprintf("pruned ~%d tokens of old tool output", freed)})
			}
			if est = estimate(msgs, req.System); float64(est) > compactAt*float64(window) {
				if c, err := a.compact(ctx, msgs); err == nil {
					msgs = c
					emit(Event{Kind: "notice", Text: "compacted older history into a summary"})
				}
			}
		}
		text, calls, err := a.complete(ctx, msgs, !req.NoTools)
		if err != nil && !req.NoTools && step == 0 && rejectsTools(err) {
			learnNoTools(req.Ref)
			emit(Event{Kind: "notice", Text: req.Ref.String() + " cannot call tools; switching to a research helper"})
			return a.helped(ctx)
		}
		if err != nil {
			return &Result{Text: final, Usage: a.usage}, err
		}
		msgs = append(msgs, msg{Role: "assistant", Text: text, Calls: calls})
		if len(calls) == 0 {
			final = text
			break
		}
		var results []toolResult
		for _, c := range calls {
			emit(Event{Kind: "tool", Tool: c.Name, Input: truncate(c.Args, 400)})
			out, isErr := a.tools.run(ctx, c.Name, c.Args)
			if len(out) > maxToolOutput {
				out = out[:maxToolOutput/2] + "\n…[" + fmt.Sprint(len(out)-maxToolOutput) + " bytes elided]…\n" + out[len(out)-maxToolOutput/2:]
			}
			sum := sha256.Sum256([]byte(out))
			receipt := fmt.Sprintf("r%d", a.tools.nextReceipt())
			sig := c.Name + "|" + c.Args
			if sig == a.lastCall {
				a.repeats++
			} else {
				a.lastCall, a.repeats = sig, 1
			}
			if a.repeats >= 3 {
				out += "\n\n[reminder] You have made this exact call several times in a row with the same result. Change your approach, or answer with what you have."
			}
			content := fmt.Sprintf("[receipt %s · sha256:%s]\n%s", receipt, hex.EncodeToString(sum[:6]), out)
			results = append(results, toolResult{ID: c.ID, Name: c.Name, Content: content, Receipt: receipt, IsError: isErr})
			emit(Event{Kind: "tool_done", Tool: c.Name, Text: truncate(out, 600), Receipt: receipt, IsError: isErr})
		}
		msgs = append(msgs, msg{Role: "user", Results: results})
		final = text
	}
	return &Result{Text: strings.TrimSpace(final), Usage: a.usage}, nil
}

// compact condenses everything but the first message and the last few into one summary.
func (a *nativeAgent) compact(ctx context.Context, msgs []msg) ([]msg, error) {
	if len(msgs) < 6 {
		return msgs, fmt.Errorf("too short")
	}
	keep := 4
	old := msgs[1 : len(msgs)-keep]
	var b strings.Builder
	for _, m := range old {
		if m.Text != "" {
			b.WriteString(m.Role + ": " + truncate(m.Text, 4000) + "\n")
		}
		for _, c := range m.Calls {
			b.WriteString("call " + c.Name + " " + truncate(c.Args, 400) + "\n")
		}
		for _, r := range m.Results {
			b.WriteString("result " + r.Receipt + ": " + truncate(r.Content, 1500) + "\n")
		}
	}
	sumReq := []msg{{Role: "user", Text: "Summarize this agent work log for the same agent to continue: what was established (with receipts), what failed and why, open threads, file paths. Be concise and exact.\n\n" + b.String()}}
	summary, _, err := a.complete(ctx, sumReq, false)
	if err != nil {
		return msgs, err
	}
	out := []msg{msgs[0], {Role: "user", Text: "[summary of earlier work]\n" + summary}, {Role: "assistant", Text: "Understood; continuing."}}
	tail := msgs[len(msgs)-keep:]
	// The tail must not start with tool results whose calls were summarized away.
	for len(tail) > 0 && len(tail[0].Results) > 0 {
		tail = tail[1:]
	}
	return append(out, tail...), nil
}

func (a *nativeAgent) complete(ctx context.Context, msgs []msg, withTools bool) (string, []call, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", nil, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt*2) * time.Second):
			}
		}
		var text string
		var calls []call
		var err error
		if a.prov.Protocol == "anthropic" {
			text, calls, err = a.anthropic(ctx, msgs, withTools)
		} else {
			text, calls, err = a.openai(ctx, msgs, withTools)
		}
		if err == nil {
			return text, calls, nil
		}
		lastErr = err
		if he, ok := err.(*httpError); !ok || (he.status != 429 && he.status < 500) {
			return "", nil, err
		}
		a.emit(Event{Kind: "notice", Text: "retrying after " + err.Error()})
	}
	return "", nil, lastErr
}

type httpError struct {
	status int
	body   string
}

func (e *httpError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.status, truncate(e.body, 600))
}

func (a *nativeAgent) post(ctx context.Context, url string, body any, headers map[string]string) (io.ReadCloser, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		e, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return nil, &httpError{status: resp.StatusCode, body: string(e)}
	}
	return resp.Body, nil
}

func sse(r io.Reader, fn func(event string, data []byte)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 32<<20)
	event := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			d := strings.TrimSpace(line[5:])
			if d == "[DONE]" {
				return nil
			}
			fn(event, []byte(d))
		case line == "":
			event = ""
		}
	}
	return sc.Err()
}

// ---------- Anthropic Messages ----------

func (a *nativeAgent) anthropic(ctx context.Context, msgs []msg, withTools bool) (string, []call, error) {
	var wire []map[string]any
	for i, m := range msgs {
		var content []map[string]any
		for _, r := range m.Results {
			content = append(content, map[string]any{"type": "tool_result", "tool_use_id": r.ID, "content": r.Content, "is_error": r.IsError})
		}
		if m.Text != "" {
			content = append(content, map[string]any{"type": "text", "text": m.Text})
		}
		for _, c := range m.Calls {
			var input any = map[string]any{}
			_ = json.Unmarshal([]byte(c.Args), &input)
			content = append(content, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": input})
		}
		if len(content) == 0 {
			content = append(content, map[string]any{"type": "text", "text": "(empty)"})
		}
		// Prompt caching: the newest message carries a cache breakpoint (the system prompt another).
		if i == len(msgs)-1 {
			content[len(content)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
		}
		wire = append(wire, map[string]any{"role": m.Role, "content": content})
	}
	body := map[string]any{"model": a.req.Ref.Model, "max_tokens": 32000, "stream": true, "messages": wire,
		"system": []map[string]any{{"type": "text", "text": a.req.System, "cache_control": map[string]string{"type": "ephemeral"}}}}
	if withTools {
		var tools []map[string]any
		for _, t := range a.tools.specs() {
			tools = append(tools, map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema})
		}
		body["tools"] = tools
	}
	if e := a.req.Ref.Effort; e != "" && e != "default" {
		body["output_config"] = map[string]any{"effort": e}
	}
	base := strings.TrimRight(a.prov.BaseURL, "/")
	rc, err := a.post(ctx, base+"/v1/messages", body, map[string]string{"x-api-key": a.key, "anthropic-version": "2023-06-01"})
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()
	var text strings.Builder
	var calls []call
	var cur *call
	var u Usage
	var streamErr string
	err = sse(rc, func(_ string, data []byte) {
		var e jmap
		if json.Unmarshal(data, &e) != nil {
			return
		}
		switch s(e, "type") {
		case "message_start":
			mu := o(o(e, "message"), "usage")
			u.Input, u.CacheRead, u.CacheWrite = n(mu, "input_tokens"), n(mu, "cache_read_input_tokens"), n(mu, "cache_creation_input_tokens")
		case "content_block_start":
			cb := o(e, "content_block")
			if s(cb, "type") == "tool_use" {
				calls = append(calls, call{ID: s(cb, "id"), Name: s(cb, "name")})
				cur = &calls[len(calls)-1]
			} else {
				cur = nil
			}
		case "content_block_delta":
			d := o(e, "delta")
			switch s(d, "type") {
			case "text_delta":
				t := s(d, "text")
				text.WriteString(t)
				a.emit(Event{Kind: "text", Text: t})
			case "thinking_delta":
				a.emit(Event{Kind: "thinking", Text: s(d, "thinking")})
			case "input_json_delta":
				if cur != nil {
					cur.Args += s(d, "partial_json")
				}
			}
		case "message_delta":
			u.Output = n(o(e, "usage"), "output_tokens")
		case "error":
			streamErr = s(o(e, "error"), "message")
		}
	})
	for i := range calls {
		if strings.TrimSpace(calls[i].Args) == "" {
			calls[i].Args = "{}"
		}
	}
	a.usage.Add(u)
	a.emit(Event{Kind: "usage", Usage: &u})
	if streamErr != "" {
		return text.String(), nil, &httpError{status: 529, body: streamErr}
	}
	return text.String(), calls, err
}

// ---------- OpenAI chat completions ----------

func (a *nativeAgent) openai(ctx context.Context, msgs []msg, withTools bool) (string, []call, error) {
	wire := []map[string]any{{"role": "system", "content": a.req.System}}
	for _, m := range msgs {
		for _, r := range m.Results {
			wire = append(wire, map[string]any{"role": "tool", "tool_call_id": r.ID, "content": r.Content})
		}
		if m.Role == "assistant" {
			am := map[string]any{"role": "assistant", "content": m.Text}
			if len(m.Calls) > 0 {
				var tc []map[string]any
				for _, c := range m.Calls {
					tc = append(tc, map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": c.Args}})
				}
				am["tool_calls"] = tc
			}
			wire = append(wire, am)
		} else if m.Text != "" {
			wire = append(wire, map[string]any{"role": "user", "content": m.Text})
		}
	}
	body := map[string]any{"model": a.req.Ref.Model, "stream": true, "messages": wire, "stream_options": map[string]any{"include_usage": true}}
	if withTools {
		var tools []map[string]any
		for _, t := range a.tools.specs() {
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema}})
		}
		body["tools"] = tools
	}
	if e := a.req.Ref.Effort; e != "" && e != "default" {
		body["reasoning_effort"] = e
	}
	rc, err := a.post(ctx, strings.TrimRight(a.prov.BaseURL, "/")+"/chat/completions", body, map[string]string{"Authorization": "Bearer " + a.key})
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()
	var text strings.Builder
	byIndex := map[int]*call{}
	var order []int
	var u Usage
	err = sse(rc, func(_ string, data []byte) {
		var e jmap
		if json.Unmarshal(data, &e) != nil {
			return
		}
		if us := o(e, "usage"); us != nil {
			cached := n(o(us, "prompt_tokens_details"), "cached_tokens") + n(us, "prompt_cache_hit_tokens")
			u = Usage{Input: max(0, n(us, "prompt_tokens")-cached), Output: n(us, "completion_tokens"), CacheRead: cached}
		}
		for _, ch := range arr(e, "choices") {
			c, _ := ch.(map[string]any)
			d := o(c, "delta")
			if t := s(d, "content"); t != "" {
				text.WriteString(t)
				a.emit(Event{Kind: "text", Text: t})
			}
			if t := s(d, "reasoning_content") + s(d, "reasoning"); t != "" {
				a.emit(Event{Kind: "thinking", Text: t})
			}
			for _, tc := range arr(d, "tool_calls") {
				t, _ := tc.(map[string]any)
				idx := n(t, "index")
				cl, ok := byIndex[idx]
				if !ok {
					cl = &call{}
					byIndex[idx] = cl
					order = append(order, idx)
				}
				if id := s(t, "id"); id != "" {
					cl.ID = id
				}
				f := o(t, "function")
				if nm := s(f, "name"); nm != "" {
					cl.Name = nm
				}
				cl.Args += s(f, "arguments")
			}
		}
	})
	var calls []call
	for i, idx := range order {
		c := *byIndex[idx]
		if c.ID == "" {
			c.ID = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1e6, i)
		}
		if strings.TrimSpace(c.Args) == "" {
			c.Args = "{}"
		}
		calls = append(calls, c)
	}
	a.usage.Add(u)
	a.emit(Event{Kind: "usage", Usage: &u})
	return text.String(), calls, err
}

// ---------- models that cannot call tools ----------

var (
	noToolsMu sync.Mutex
	noTools   = map[string]bool{}
)

// cannotCallTools reports what was learned from use (SieveSci: capabilities learned from use).
func cannotCallTools(r Ref) bool {
	noToolsMu.Lock()
	defer noToolsMu.Unlock()
	return noTools[r.String()]
}
func learnNoTools(r Ref) { noToolsMu.Lock(); noTools[r.String()] = true; noToolsMu.Unlock() }

// rejectsTools recognises an endpoint refusing a request because it carried tools.
func rejectsTools(err error) bool {
	he, ok := err.(*httpError)
	if !ok || he.status != 400 && he.status != 422 && he.status != 404 {
		return false
	}
	b := strings.ToLower(he.body)
	return strings.Contains(b, "tool") || strings.Contains(b, "function call") || strings.Contains(b, "function_call") || strings.Contains(b, "functions")
}

// helped runs a model that cannot call tools: DeepSeek (server-side web search and URL reading)
// researches the assignment first, and the model works from that cited evidence, without tools.
func (a *nativeAgent) helped(ctx context.Context) (*Result, error) {
	prompt := a.req.Prompt
	if Key("deepseek") != "" {
		a.emit(Event{Kind: "tool", Tool: "research_helper", Input: "DeepSeek web search and reading"})
		brief, err := science.Research(ctx, "Gather the published evidence someone needs for this assignment (definitions, exact results, data, sources). Assignment:\n\n"+truncate(prompt, 6000))
		if err == nil {
			a.emit(Event{Kind: "tool_done", Tool: "research_helper", Text: truncate(brief, 600)})
			prompt += "\n\n---\n\n## Evidence gathered for you by a research helper (DeepSeek web search and page reading, with sources)\n\n" + brief +
				"\n\nYou cannot run tools or code in this session: work from this evidence and the files' contents quoted above, and say plainly what you could not check."
		} else {
			a.emit(Event{Kind: "tool_done", Tool: "research_helper", IsError: true, Text: err.Error()})
		}
	} else {
		prompt += "\n\n(You cannot run tools in this session, and no research helper is configured: answer from what you know, and mark every claim you could not check.)"
	}
	text, _, err := a.complete(ctx, []msg{{Role: "user", Text: prompt}}, false)
	if err != nil {
		return &Result{Usage: a.usage}, err
	}
	return &Result{Text: strings.TrimSpace(text), Usage: a.usage}, nil
}
