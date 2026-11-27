package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"ricercar/internal/agent"
	"ricercar/internal/engine"
	"ricercar/internal/integrity"
)

// runAgent and discoverModels are replaced in tests.
var runAgent = agent.Run

var discoverModels = func(ctx context.Context) []agent.ModelOption { return agent.Available(agent.Discover(ctx, false)) }

// drive runs the protocol until the run is done, stopped, or cancelled.
func (sw *Swarm) drive(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			sw.fail(fmt.Errorf("internal error: %v", r))
		}
		sw.mu.Lock()
		sw.cancel = nil
		sw.paused = false
		sw.mu.Unlock()
	}()
	sw.refreshModels(ctx)
	if len(sw.models) == 0 {
		sw.mu.Lock()
		sw.Status, sw.Error = "needs_you", "No model is available: sign in to Claude Code, Codex or Antigravity, or add an API key in Settings."
		sw.saveLocked()
		sw.mu.Unlock()
		sw.emitSwarm()
		sw.post("engine", "error", sw.Error)
		return
	}
	sw.ensureCoordinator()
	for {
		if ctx.Err() != nil {
			return
		}
		if !sw.waitIfPaused(ctx) {
			return
		}
		st, err := sw.run.Load()
		if err != nil {
			sw.fail(err)
			return
		}
		switch st.Phase {
		case "done":
			sw.finish("done")
			return
		case "stopped":
			sw.finish("stopped")
			return
		}
		err = sw.step(ctx, st)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			sw.fail(err)
			return
		}
	}
}

func (sw *Swarm) waitIfPaused(ctx context.Context) bool {
	sw.mu.Lock()
	paused, ch := sw.paused, sw.resume
	sw.mu.Unlock()
	if !paused {
		return true
	}
	select {
	case <-ch:
		return true
	case <-ctx.Done():
		return false
	}
}

func (sw *Swarm) fail(err error) {
	sw.mu.Lock()
	sw.Status, sw.Error = "failed", err.Error()
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitSwarm()
	sw.post("engine", "error", "The swarm stopped on an error: "+err.Error()+" — fix the cause and press Resume; finished work is kept.")
}

func (sw *Swarm) finish(status string) {
	sw.narrate(context.Background(), true)
	sw.setStatus(status)
	sw.setStage("")
}

func (sw *Swarm) ensureCoordinator() {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if c := sw.hub.Settings().Coordinator; c != "" && sw.availableLocked(c) {
		sw.Coordinator = c
	}
	if sw.Coordinator == "" || !sw.availableLocked(sw.Coordinator) {
		sw.mu.Unlock()
		c := sw.pick("orchestrator", "", nil)
		sw.mu.Lock()
		sw.Coordinator = c
	}
}

func (sw *Swarm) availableLocked(ref string) bool {
	for _, m := range sw.models {
		if m.Ref == ref {
			return true
		}
	}
	return false
}

// step does the next protocol step.
func (sw *Swarm) step(ctx context.Context, st *engine.State) error {
	r := sw.run
	switch st.Phase {
	case "literature":
		if !sw.Planned {
			return sw.planRun(ctx, st)
		}
		return sw.planRound(ctx, st)
	case "consolidation":
		return sw.consolidate(ctx, st)
	}
	rd := st.Rounds[len(st.Rounds)-1]
	if rd.Status == "open" {
		var brief, draft, solo []*engine.Slot
		for _, s := range rd.Slots {
			if s.Abandoned != "" {
				continue
			}
			switch {
			case !s.Briefing:
				brief = append(brief, s)
			case !s.Draft:
				draft = append(draft, s)
			case s.Solo == "":
				solo = append(solo, s)
			}
		}
		switch {
		case len(brief) > 0:
			sw.setStage(fmt.Sprintf("Round %s · briefings", roman(rd.N)))
			return sw.parallel(ctx, brief, func(s *engine.Slot) error { return sw.summarize(ctx, st, rd, s) })
		case len(draft) > 0:
			sw.setStage(fmt.Sprintf("Round %s · investigation", roman(rd.N)))
			return sw.parallel(ctx, draft, func(s *engine.Slot) error { return sw.investigate(ctx, st, rd, s) })
		case len(solo) > 0:
			sw.setStage(fmt.Sprintf("Round %s · solo verification", roman(rd.N)))
			return sw.parallel(ctx, solo, func(s *engine.Slot) error { return sw.soloVerify(ctx, st, rd, s) })
		case !rd.Cross:
			if !hasDraft(rd) {
				break
			}
			sw.setStage(fmt.Sprintf("Round %s · cross verification", roman(rd.N)))
			return sw.crossVerify(ctx, st, rd)
		}
		res, err := r.CloseRound()
		if err != nil {
			return err
		}
		sw.afterClose(rd.N, res)
		return nil
	}
	if !rd.AuditDone {
		sw.setStage(fmt.Sprintf("Round %s · audit", roman(rd.N)))
		return sw.audit(ctx, st, rd)
	}
	ledger, err := r.LoadLedger()
	if err != nil {
		return err
	}
	var pending []*engine.Lemma
	for _, l := range ledger.Lemmas {
		if l.Status == "pending" && l.Round == rd.N {
			pending = append(pending, l)
		}
	}
	if len(pending) > 0 {
		sw.setStage(fmt.Sprintf("Round %s · lemma verification", roman(rd.N)))
		return sw.parallel(ctx, pending, func(l *engine.Lemma) error { return sw.verifyLemma(ctx, st, l, ledger) })
	}
	if st.InstructionsVersion < rd.N {
		sw.setStage(fmt.Sprintf("Round %s · process review", roman(rd.N)))
		if err := sw.advise(ctx, st, rd); err != nil {
			return err
		}
		sw.narrate(ctx, false)
		return nil
	}
	return sw.planRound(ctx, st)
}

func hasDraft(rd *engine.Round) bool {
	for _, s := range rd.Slots {
		if s.Draft {
			return true
		}
	}
	return false
}

func parallelDo[T any](ctx context.Context, sw *Swarm, items []T, fn func(T) error) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for _, it := range items {
		wg.Add(1)
		go func(it T) {
			defer wg.Done()
			if !sw.lim.acquire(ctx) {
				return
			}
			defer sw.lim.release()
			if err := fn(it); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}(it)
	}
	wg.Wait()
	// Only infrastructure errors stop the swarm; protocol outcomes were handled per item.
	for _, e := range errs {
		var fatal *fatalError
		if errors.As(e, &fatal) {
			return e
		}
	}
	return nil
}

func (sw *Swarm) parallel(ctx context.Context, items any, fn any) error {
	switch v := items.(type) {
	case []*engine.Slot:
		return parallelDo(ctx, sw, v, fn.(func(*engine.Slot) error))
	case []*engine.Lemma:
		return parallelDo(ctx, sw, v, fn.(func(*engine.Lemma) error))
	}
	return nil
}

type fatalError struct{ err error }

func (f *fatalError) Error() string { return f.err.Error() }
func (f *fatalError) Unwrap() error { return f.err }

func roman(n int) string {
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

// ---------- spawning agents ----------

type job struct {
	role, id, assignment, purpose string
	round                         int
	ref                           string
	prompt                        string
	links                         []string
	noTools                       bool
	// accept applies the agent's answer through the engine; a protocol error goes back to the agent.
	accept func(ans map[string]any, m *Member) error
}

var jsonBlock = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// ExtractJSON finds the answer contract: the last fenced json block, else the last balanced object.
func ExtractJSON(text string) (map[string]any, error) {
	ms := jsonBlock.FindAllStringSubmatch(text, -1)
	for i := len(ms) - 1; i >= 0; i-- {
		var v map[string]any
		if json.Unmarshal([]byte(ms[i][1]), &v) == nil {
			return v, nil
		}
	}
	// The last balanced {...}.
	for end := strings.LastIndex(text, "}"); end >= 0; end = strings.LastIndex(text[:end], "}") {
		depth := 0
		for i := end; i >= 0; i-- {
			switch text[i] {
			case '}':
				depth++
			case '{':
				depth--
			}
			if depth == 0 {
				var v map[string]any
				if json.Unmarshal([]byte(text[i:end+1]), &v) == nil {
					return v, nil
				}
				break
			}
		}
		if end == 0 {
			break
		}
	}
	return nil, errors.New("no ```json block found at the end of your answer")
}

func (sw *Swarm) context(m *Member) string {
	st, _ := sw.run.Load()
	domain := "general"
	if st != nil {
		domain = st.Config.Domain
	}
	ws := sw.hub.Settings().Workspace
	lessons := filepath.Join(ws, ".ricercar", "LESSONS.md")
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n## This run\n\n- Run directory (read only): %s\n- Your directory (write here): %s\n- Your member id: %s\n- Domain: %s\n- Today: %s\n",
		sw.Dir, m.Dir, m.ID, domain, time.Now().Format("2006-01-02"))
	if _, err := os.Stat(lessons); err == nil {
		fmt.Fprintf(&b, "- Process lessons from earlier runs in this workspace (process only, no results): %s\n", lessons)
	}
	return b.String()
}

// spawn runs one agent: charges it, streams its work to the board and the member view, then puts
// its answer through the engine. A refused answer goes back to the same conversation (twice at
// most); a kernel failure is retried once on another model (SieveSci: never a silent pass).
func (sw *Swarm) spawn(ctx context.Context, j job) (*Member, error) {
	ref := j.ref
	tried := map[string]bool{}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			ref = sw.pickExcept(j.role, tried)
			if ref == "" {
				break
			}
			sw.post("coordinator", "decision", fmt.Sprintf("%s failed on %s (%s); retrying once on %s.", j.id, j.ref, truncate(lastErr.Error(), 160), ref))
		}
		tried[ref] = true
		id := j.id
		if attempt > 0 {
			id += "-b"
		}
		m, err := sw.runMember(ctx, j, id, ref)
		if err == nil {
			return m, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return m, ctx.Err()
		}
		if engine.IsProtocol(err) {
			return m, err // the agent answered but kept breaking the protocol: no retry on another model
		}
	}
	return nil, lastErr
}

func (sw *Swarm) pickExcept(role string, tried map[string]bool) string {
	used := map[string]int{}
	for r := range tried {
		used[r] = 100
	}
	ref := sw.pick(role, "", used)
	if tried[ref] {
		return ""
	}
	return ref
}

func (sw *Swarm) runMember(ctx context.Context, j job, id, refStr string) (*Member, error) {
	ref := agent.ParseRef(refStr)
	dir := filepath.Join(sw.Dir, "agents", id)
	_ = os.MkdirAll(dir, 0o755)
	m := &Member{ID: id, Role: j.role, Ref: refStr, Assignment: j.assignment, Purpose: j.purpose, Round: j.round,
		Status: "running", Started: now(), Dir: dir, Links: j.links, Steps: []Step{}, inbox: make(chan string, 8)}
	sw.mu.Lock()
	sw.Members = append(sw.Members, m)
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitMember(m, true)
	if _, _, err := sw.run.Charge(engine.ChargeArgs{Role: j.role, Model: refStr, Assignment: j.assignment, Reason: j.purpose}); err != nil {
		sw.endMember(m, "failed", err.Error())
		return m, err
	}
	sw.provenance(id, "start", map[string]any{"role": j.role, "model": refStr, "assignment": j.assignment})
	settings := sw.hub.Settings()
	timeout := time.Duration(settings.Timeout) * time.Minute
	if timeout <= 0 {
		timeout = 90 * time.Minute
	}
	req := agent.Request{Ref: ref, System: rolePrompt("common") + "\n\n" + rolePrompt(j.role) + sw.context(m), Prompt: j.prompt, Cwd: dir,
		ReadRoots: []string{sw.Dir, settings.Workspace}, MCP: sw.hub.MCP, Timeout: timeout, Inbox: m.inbox, NoTools: j.noTools}
	var evidence strings.Builder
	var receipts []integrity.Receipt
	emit := func(e agent.Event) {
		sw.mu.Lock()
		switch e.Kind {
		case "text":
			m.Reply += e.Text
			if len(m.Reply) > 6000 {
				m.Reply = m.Reply[len(m.Reply)-6000:]
			}
		case "tool", "tool_done", "notice", "error":
			text := e.Input
			if e.Kind != "tool" {
				text = e.Text
			}
			m.Steps = append(m.Steps, Step{At: now(), Kind: e.Kind, Tool: e.Tool, Text: truncate(text, 500), Receipt: e.Receipt, IsError: e.IsError})
			if len(m.Steps) > 80 {
				m.Steps = m.Steps[len(m.Steps)-80:]
			}
			low := strings.ToLower(e.Tool + " " + e.Input)
			if e.Kind == "tool" && (strings.Contains(low, "search") || strings.Contains(low, "webfetch") || strings.Contains(low, "web_fetch") || strings.Contains(low, "read_url") || strings.Contains(low, "paper_lookup")) {
				m.Searched = true
			}
			if e.Kind == "tool_done" {
				evidence.WriteString(e.Text + "\n")
				rid := e.Receipt
				if rid == "" {
					rid = fmt.Sprintf("%s#%d", id, len(receipts)+1)
				}
				tool := e.Tool
				if tool == "" || tool == "shell" {
					tool = "bash"
				}
				receipts = append(receipts, integrity.Receipt{ID: rid, Tool: tool, OK: !e.IsError, Output: e.Text})
			}
		case "usage":
			if e.Usage != nil {
				m.Usage.Add(*e.Usage)
				sw.Usage.Add(*e.Usage)
			}
		}
		sw.mu.Unlock()
		if e.Kind == "tool" || e.Kind == "tool_done" {
			sw.provenance(id, e.Kind, map[string]any{"tool": e.Tool, "receipt": e.Receipt, "text": truncate(e.Input+e.Text, 300), "error": e.IsError})
		}
		sw.emitMember(m, e.Kind != "text")
	}
	res, err := runAgent(ctx, req, emit)
	for repair := 0; ; repair++ {
		if err != nil {
			sw.endMember(m, "failed", err.Error())
			return m, err
		}
		sw.mu.Lock()
		m.Session = res.SessionID
		m.Reply = truncate(res.Text, 6000)
		sw.mu.Unlock()
		ans, perr := ExtractJSON(res.Text)
		if perr == nil {
			perr = j.accept(ans, m)
		}
		if perr == nil {
			if note, _ := ans["board"].(string); strings.TrimSpace(note) != "" {
				sw.post(id, "note", truncate(note, 400))
			}
			// SieveSci's narrative check of the agent's own reply against its tool results.
			sigs := integrity.ScanNarrative(res.Text, receipts)
			sw.provenance(id, "answer", truncate(res.Text, 2000))
			sw.endMember(m, "done", "")
			sw.mu.Lock()
			if j.role != "investigator" && len(sigs) > 0 {
				sw.Signals[id] = append(sw.Signals[id], sigs...)
			}
			if j.role == "investigator" {
				sw.Signals[j.assignment] = append(sw.Signals[j.assignment], sigs...)
				if !m.Searched {
					sw.Signals[j.assignment] = append(sw.Signals[j.assignment], integrity.Signal{Kind: "ungrounded", Severity: 2, Detail: "the investigator ran no web or literature search during this attempt"})
				}
				g := integrity.CheckGrounding(readBody(ans), sw.library(), evidence.String()+sw.literatureText()+sw.agentFiles(m.Dir))
				sw.Grounding[j.assignment] = g
			}
			sw.saveLocked()
			sw.mu.Unlock()
			return m, nil
		}
		if repair >= 2 || ctx.Err() != nil {
			sw.endMember(m, "failed", "answer refused: "+perr.Error())
			if engine.IsProtocol(perr) {
				return m, perr
			}
			return m, &engine.Error{Msg: perr.Error()}
		}
		sw.post("engine", "engine", fmt.Sprintf("%s: answer refused (%s); asked to correct it.", id, truncate(perr.Error(), 240)))
		fix := "The Ricercar engine refused your answer: " + perr.Error() + "\n\nCorrect what it says (write any files it needs in your directory) and end with the ```json block again."
		if res.SessionID != "" && agent.IsCLI(ref.Kernel) {
			req.Resume, req.Prompt = res.SessionID, fix
		} else {
			req.Resume, req.Prompt = "", j.prompt+"\n\n---\n\nYour previous answer was:\n\n"+truncate(res.Text, 20000)+"\n\n---\n\n"+fix
		}
		res, err = runAgent(ctx, req, emit)
	}
}

func (sw *Swarm) endMember(m *Member, status, errText string) {
	sw.mu.Lock()
	m.Status, m.Ended, m.Error = status, now(), errText
	if m.inbox != nil {
		close(m.inbox)
		m.inbox = nil
	}
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitMember(m, true)
	sw.provenance(m.ID, "end", map[string]any{"status": status, "error": errText})
	sw.notebook(fmt.Sprintf("%s (%s, %s) %s%s", m.ID, m.Role, m.Ref, status, map[bool]string{true: ": " + truncate(errText, 200), false: ""}[errText != ""]))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ---------- reading answers ----------

func str(a map[string]any, k string) string {
	switch v := a[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return fmt.Sprint(v)
	}
	return ""
}

func strs(a map[string]any, k string) []string {
	var out []string
	switch v := a[k].(type) {
	case []any:
		for _, x := range v {
			switch y := x.(type) {
			case string:
				out = append(out, y)
			default:
				b, _ := json.Marshal(y)
				out = append(out, string(b))
			}
		}
	case string:
		if v != "" {
			out = []string{v}
		}
	}
	return out
}

// text reads a field given inline or as `<field>_file` (an absolute path the agent wrote).
func text(a map[string]any, field string) (string, error) {
	if p := str(a, field+"_file"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("%s_file must be an absolute path", field)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("cannot read %s_file: %v", field, err)
		}
		if len(b) > 4<<20 {
			return "", fmt.Errorf("%s_file is larger than 4 MiB", field)
		}
		return string(b), nil
	}
	if s := str(a, field); s != "" {
		return s, nil
	}
	return "", &engine.Error{Msg: fmt.Sprintf("%s (or %s_file) is required", field, field)}
}

func readBody(a map[string]any) string { t, _ := text(a, "body"); return t }

func decode[T any](a map[string]any, k string) T {
	var v T
	if x, ok := a[k]; ok {
		b, _ := json.Marshal(x)
		_ = json.Unmarshal(b, &v)
	}
	return v
}

func objections(a map[string]any) []engine.Objection {
	var out []engine.Objection
	if l, ok := a["objections"].([]any); ok {
		for _, x := range l {
			switch y := x.(type) {
			case string:
				out = append(out, engine.Objection{Issue: y, Severity: "major"})
			case map[string]any:
				out = append(out, engine.Objection{Location: str(y, "location"), Issue: str(y, "issue"), Severity: str(y, "severity")})
			}
		}
	}
	return out
}

func fragments(a map[string]any) []engine.Fragment {
	var out []engine.Fragment
	if l, ok := a["confirmed_fragments"].([]any); ok {
		for _, x := range l {
			switch y := x.(type) {
			case string:
				out = append(out, engine.Fragment{Statement: y})
			case map[string]any:
				out = append(out, engine.Fragment{Statement: str(y, "statement"), Location: str(y, "location")})
			}
		}
	}
	return out
}

func (sw *Swarm) literatureText() string {
	var b strings.Builder
	es, _ := os.ReadDir(filepath.Join(sw.Dir, "literature"))
	for _, e := range es {
		if x, err := os.ReadFile(filepath.Join(sw.Dir, "literature", e.Name())); err == nil {
			b.Write(x)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// agentFiles is the text an agent produced in its directory (outputs, logs, csv), as evidence for
// numbers it reports.
func (sw *Swarm) agentFiles(dir string) string {
	var b strings.Builder
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || info.Size() > 2<<20 || b.Len() > 8<<20 {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".png" || ext == ".jpg" || ext == ".pdf" || ext == ".pkl" || ext == ".npy" {
			return nil
		}
		if x, err := os.ReadFile(p); err == nil {
			b.Write(x)
			b.WriteByte('\n')
		}
		return nil
	})
	return b.String()
}

var doiInNote = regexp.MustCompile(`\b10\.\d{4,9}/[-._;()/:A-Za-z0-9]*[A-Za-z0-9]`)

// library: the papers the literature notes cite (DOIs), so the grounding check resolves them.
func (sw *Swarm) library() integrity.Library {
	var lib integrity.Library
	for _, d := range doiInNote.FindAllString(sw.literatureText(), -1) {
		lib = append(lib, integrity.Paper{Key: d, DOI: d})
	}
	return lib
}

func (sw *Swarm) codeSignals(slot string, artifacts []string, body string) []integrity.Signal {
	var out []integrity.Signal
	for _, p := range artifacts {
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".py" && ext != ".r" && ext != ".sh" && ext != ".jl" && ext != ".ipynb" && ext != ".rmd" && ext != ".qmd" {
			continue
		}
		if b, err := os.ReadFile(p); err == nil && len(b) < 4<<20 {
			out = append(out, integrity.ScanCode(string(b), filepath.Base(p))...)
		}
	}
	for _, blk := range regexp.MustCompile("(?s)```(?:python|py|r|R|bash|sh)\\n(.*?)```").FindAllStringSubmatch(body, -1) {
		out = append(out, integrity.ScanCode(blk[1], slot+" (code in the candidate)")...)
	}
	return out
}

// signalsText is what verifiers are asked to rule on (SieveSci: signals decide what the checker
// reviews; they are findings, not verdicts).
func (sw *Swarm) signalsText(slot string) string {
	sw.mu.Lock()
	sigs := sw.Signals[slot]
	g, hasG := sw.Grounding[slot]
	sw.mu.Unlock()
	if len(sigs) == 0 && (!hasG || g.Clean()) {
		return "Host-detected signals: none."
	}
	var b strings.Builder
	b.WriteString("Host-detected signals (deterministic scans, not verdicts — rule on each one in your objections or checklist):\n")
	for _, s := range sigs {
		b.WriteString("- " + s.String() + "\n")
	}
	if hasG && !g.Clean() {
		b.WriteString("- [grounding] " + g.Summary() + "\n")
	}
	return b.String()
}
