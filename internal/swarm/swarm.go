// Package swarm is the Ricercar swarm: a coordinator that drives the protocol of the state engine
// with a team of agents on whatever kernels the person has (Claude Code, Codex, Antigravity, Gemini
// CLI, APIs), a shared board, a member list, a graph of who read and judged whom, and an overview.
//
// The coordinator's decisions (how big the run is, which directions, which model for every agent,
// when to consolidate) are made by an orchestrator model from protocol facts only; everything else
// — the order of steps, double verification, ledger admission — is enforced by the engine. The loop
// is a state machine over the engine's files, so a run resumes where it stopped.
package swarm

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ricercar/internal/agent"
	"ricercar/internal/engine"
	"ricercar/internal/integrity"
)

//go:embed roles/*.md
var rolesFS embed.FS

func rolePrompt(name string) string {
	b, _ := rolesFS.ReadFile("roles/" + name + ".md")
	return string(b)
}

// Settings the person controls (the rest the coordinator decides).
type Settings struct {
	Workspace   string            `json:"workspace"`
	Coordinator string            `json:"coordinator"` // model ref; "" = the coordinator picks the strongest available
	Parallel    int               `json:"parallel"`    // agents at once
	Priority    string            `json:"priority"`    // quality | balanced | economy
	Pins        map[string]string `json:"pins"`        // role -> model ref
	Kernels     []string          `json:"kernels"`     // allowed kernels; empty = every ready one
	Narrate     bool              `json:"narrate"`     // an LLM narrator after each round
	Timeout     int               `json:"timeout_minutes"`
}

type Step struct {
	At      string `json:"at"`
	Kind    string `json:"kind"`
	Tool    string `json:"tool,omitempty"`
	Text    string `json:"text"`
	Receipt string `json:"receipt,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
}

type Member struct {
	ID         string      `json:"id"`
	Role       string      `json:"role"`
	Ref        string      `json:"ref"`
	Assignment string      `json:"assignment"`
	Purpose    string      `json:"purpose"`
	Round      int         `json:"round"`
	Status     string      `json:"status"` // queued | running | done | failed | cancelled
	Started    string      `json:"started,omitempty"`
	Ended      string      `json:"ended,omitempty"`
	Usage      agent.Usage `json:"usage"`
	Session    string      `json:"session,omitempty"`
	Error      string      `json:"error,omitempty"`
	Reply      string      `json:"reply,omitempty"` // the tail of the latest reply
	Steps      []Step      `json:"steps"`
	Links      []string    `json:"links,omitempty"` // members whose work this one read or judged
	Dir        string      `json:"dir"`
	Searched   bool        `json:"searched"` // grounding: did it search the web or literature
	inbox      chan string
}

type Post struct {
	ID   int    `json:"id"`
	At   string `json:"at"`
	From string `json:"from"` // member id, "coordinator", "engine", "you"
	To   string `json:"to,omitempty"`
	Kind string `json:"kind"` // note | decision | engine | person | contested | signal | error
	Text string `json:"text"`
}

type Contest struct {
	Slot   string `json:"slot"`
	Round  int    `json:"round"`
	Solo   string `json:"solo"`
	Cross  string `json:"cross"`
	Reason string `json:"reason"`
}

// Swarm is one run's team.
type Swarm struct {
	mu          sync.Mutex
	RunID       string                         `json:"run_id"`
	Dir         string                         `json:"dir"`
	Title       string                         `json:"title"`
	Status      string                         `json:"status"` // running | paused | interrupted | needs_you | done | stopped | failed
	Stage       string                         `json:"stage"`
	Overview    string                         `json:"overview"`
	OverviewBy  string                         `json:"overview_by,omitempty"` // "narrator" when a model wrote it
	Coordinator string                         `json:"coordinator"`
	Planned     bool                           `json:"planned"`
	Members     []*Member                      `json:"members"`
	Board       []Post                         `json:"board"`
	Contested   []Contest                      `json:"contested"`
	Signals     map[string][]integrity.Signal  `json:"signals"`
	Grounding   map[string]integrity.Grounding `json:"grounding"`
	Plan        map[string]string              `json:"plan"` // assignment -> model ref, set by the coordinator
	Fragments   []engine.Fragment              `json:"fragments"`
	Messages    []string                       `json:"messages"` // from the person, for the next decision
	Error       string                         `json:"error,omitempty"`
	Started     string                         `json:"started"`
	Updated     string                         `json:"updated"`
	Usage       agent.Usage                    `json:"usage"`
	AuditTries  int                            `json:"audit_tries"`
	Concurrency int                            `json:"concurrency"`        // agents at once for this run; 0 = the setting
	StartAt     string                         `json:"start_at,omitempty"` // a scheduled (idle-time) start

	hub     *Hub
	run     *engine.Run
	cancel  context.CancelFunc
	paused  bool
	resume  chan struct{}
	prov    string
	dirty   bool
	lastEmt map[string]time.Time
	models  []agent.ModelOption
	lim     *limiter
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (sw *Swarm) path() string { return filepath.Join(sw.Dir, "swarm.json") }

func (sw *Swarm) saveLocked() {
	sw.Updated = now()
	b, err := json.MarshalIndent(sw, "", " ")
	if err != nil {
		return
	}
	tmp := sw.path() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, sw.path())
	}
	sw.dirty = false
}

func (sw *Swarm) save() { sw.mu.Lock(); sw.saveLocked(); sw.mu.Unlock() }

// post adds a board message.
func (sw *Swarm) post(from, kind, text string) {
	sw.mu.Lock()
	p := Post{ID: len(sw.Board) + 1, At: now(), From: from, Kind: kind, Text: strings.TrimSpace(text)}
	sw.Board = append(sw.Board, p)
	if len(sw.Board) > 3000 {
		sw.Board = sw.Board[len(sw.Board)-3000:]
	}
	sw.saveLocked()
	sw.mu.Unlock()
	sw.hub.emit("post", map[string]any{"dir": sw.Dir, "post": p})
	sw.notebook(fmt.Sprintf("**%s** (%s): %s", from, kind, p.Text))
}

func (sw *Swarm) setStage(s string) {
	sw.mu.Lock()
	sw.Stage = s
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitSwarm()
}

func (sw *Swarm) setStatus(s string) {
	sw.mu.Lock()
	sw.Status = s
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitSwarm()
}

func (sw *Swarm) emitSwarm() {
	sw.mu.Lock()
	card := sw.cardLocked()
	sw.mu.Unlock()
	sw.hub.emit("swarm", card)
}

// Card is the light summary of a swarm for lists and headers.
type Card struct {
	Dir      string      `json:"dir"`
	RunID    string      `json:"run_id"`
	Title    string      `json:"title"`
	Status   string      `json:"status"`
	Stage    string      `json:"stage"`
	Overview string      `json:"overview"`
	Phase    string      `json:"phase"`
	Rounds   int         `json:"rounds"`
	Members  int         `json:"members"`
	Running  int         `json:"running"`
	Updated  string      `json:"updated"`
	Usage    agent.Usage `json:"usage"`
}

func (sw *Swarm) cardLocked() Card {
	c := Card{Dir: sw.Dir, RunID: sw.RunID, Title: sw.Title, Status: sw.Status, Stage: sw.Stage, Overview: sw.Overview, Members: len(sw.Members), Updated: sw.Updated, Usage: sw.Usage}
	for _, m := range sw.Members {
		if m.Status == "running" {
			c.Running++
		}
	}
	if sw.run != nil {
		if st, err := sw.run.Load(); err == nil {
			c.Phase, c.Rounds = st.Phase, len(st.Rounds)
		}
	}
	return c
}

func (sw *Swarm) emitMember(m *Member, force bool) {
	sw.mu.Lock()
	if !force {
		if t, ok := sw.lastEmt[m.ID]; ok && time.Since(t) < 350*time.Millisecond {
			sw.mu.Unlock()
			return
		}
	}
	sw.lastEmt[m.ID] = time.Now()
	cp := *m
	cp.Steps = append([]Step(nil), m.Steps...)
	sw.mu.Unlock()
	sw.hub.emit("member", map[string]any{"dir": sw.Dir, "member": cp})
}

// provenance appends a hash-chained entry (SieveSci's audit log): each entry carries the hash of
// the previous one, so any later edit to the log shows.
func (sw *Swarm) provenance(actor, kind string, detail any) {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.prov == "" {
		sw.prov = lastProvHash(filepath.Join(sw.Dir, "provenance.jsonl"))
	}
	e := map[string]any{"t": now(), "actor": actor, "kind": kind, "detail": detail, "prev": sw.prov}
	b, _ := json.Marshal(e)
	h := sha256.Sum256(b)
	sw.prov = hex.EncodeToString(h[:])
	e["hash"] = sw.prov
	b, _ = json.Marshal(e)
	f, err := os.OpenFile(filepath.Join(sw.Dir, "provenance.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.Write(append(b, '\n'))
		f.Close()
	}
}

func lastProvHash(file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return "genesis"
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var e struct {
		Hash string `json:"hash"`
	}
	if len(lines) > 0 && json.Unmarshal([]byte(lines[len(lines)-1]), &e) == nil && e.Hash != "" {
		return e.Hash
	}
	return "genesis"
}

// VerifyProvenance recomputes the chain; it returns the first broken line (0 if intact).
func VerifyProvenance(dir string) (entries int, broken int) {
	b, err := os.ReadFile(filepath.Join(dir, "provenance.jsonl"))
	if err != nil {
		return 0, 0
	}
	prev := "genesis"
	for i, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l == "" {
			continue
		}
		var e map[string]any
		if json.Unmarshal([]byte(l), &e) != nil {
			return i, i + 1
		}
		hash, _ := e["hash"].(string)
		delete(e, "hash")
		if p, _ := e["prev"].(string); p != prev {
			return i, i + 1
		}
		raw, _ := json.Marshal(e) // map keys encode sorted, as when the entry was hashed
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != hash {
			return i, i + 1
		}
		prev = hash
		entries = i + 1
	}
	return entries, 0
}

func (sw *Swarm) notebook(line string) {
	f, err := os.OpenFile(filepath.Join(sw.Dir, "notebook.md"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "- %s — %s\n", time.Now().Format("2006-01-02 15:04"), strings.ReplaceAll(line, "\n", " "))
}

// ---------- the hub ----------

// Hub holds every swarm the app knows and sends their events to the front end.
type Hub struct {
	mu       sync.Mutex
	swarms   map[string]*Swarm
	Emit     func(kind string, payload any)
	Settings func() Settings
	// KeepAwake holds the computer awake while any swarm works (desktop app); it returns the release.
	KeepAwake func(reason string) func()
	awake     func()
	// MCP is how CLI agents start our literature tool server (this executable + "mcp").
	MCP []string
}

func NewHub(settings func() Settings, emit func(string, any)) *Hub {
	return &Hub{swarms: map[string]*Swarm{}, Settings: settings, Emit: emit}
}

func (h *Hub) emit(kind string, payload any) {
	if h.Emit != nil {
		h.Emit(kind, payload)
	}
}

// Get returns the swarm of a run, loading it from disk the first time.
func (h *Hub) Get(dir string) (*Swarm, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if sw := h.swarms[dir]; sw != nil {
		return sw, nil
	}
	run, err := engine.Open(dir)
	if err != nil {
		return nil, err
	}
	st, err := run.Load()
	if err != nil {
		return nil, err
	}
	sw := &Swarm{Dir: dir, RunID: st.RunID, Title: st.Title, Status: "idle", hub: h, run: run, lastEmt: map[string]time.Time{},
		Signals: map[string][]integrity.Signal{}, Grounding: map[string]integrity.Grounding{}, Plan: map[string]string{}}
	if b, err := os.ReadFile(filepath.Join(dir, "swarm.json")); err == nil {
		_ = json.Unmarshal(b, sw)
		sw.hub, sw.run, sw.lastEmt = h, run, map[string]time.Time{}
	}
	if sw.Signals == nil {
		sw.Signals = map[string][]integrity.Signal{}
	}
	if sw.Grounding == nil {
		sw.Grounding = map[string]integrity.Grounding{}
	}
	if sw.Plan == nil {
		sw.Plan = map[string]string{}
	}
	switch st.Phase {
	case "done":
		sw.Status = "done"
	case "stopped":
		sw.Status = "stopped"
	default:
		if sw.Status == "running" || sw.Status == "paused" {
			sw.Status = "interrupted" // the app quit while it ran; Resume continues from the files
		}
	}
	for _, m := range sw.Members {
		if m.Status == "running" || m.Status == "queued" {
			m.Status, m.Error = "cancelled", "interrupted when the app quit"
		}
	}
	h.swarms[dir] = sw
	return sw, nil
}

// List returns the runs of the workspace, newest first.
func (h *Hub) List() []Card {
	ws := h.Settings().Workspace
	var out []Card
	for _, ri := range engine.ListRuns(ws) {
		sw, err := h.Get(ri.Dir)
		if err != nil {
			continue
		}
		sw.mu.Lock()
		out = append(out, sw.cardLocked())
		sw.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out
}

type CreateArgs struct {
	Question    string            `json:"question"`
	Title       string            `json:"title,omitempty"`
	Domain      string            `json:"domain,omitempty"`
	SingleModel string            `json:"single_model,omitempty"`
	Pins        map[string]string `json:"pins,omitempty"`
	Priority    string            `json:"priority,omitempty"`
	StartAt     string            `json:"start_at,omitempty"` // RFC 3339; empty = now
}

// Create starts a new run and its swarm.
func (h *Hub) Create(a CreateArgs) (*Swarm, error) {
	s := h.Settings()
	if s.Workspace == "" {
		return nil, fmt.Errorf("choose a workspace folder first (Settings)")
	}
	if err := os.MkdirAll(s.Workspace, 0o755); err != nil {
		return nil, err
	}
	pins := map[string]string{}
	for k, v := range s.Pins {
		pins[k] = v
	}
	for k, v := range a.Pins {
		pins[k] = v
	}
	pr := a.Priority
	if pr == "" {
		pr = s.Priority
	}
	run, st, err := engine.Init(engine.InitArgs{Workspace: s.Workspace, Problem: a.Question, Title: a.Title, Priority: pr, Pins: pins, SingleModel: a.SingleModel, Domain: a.Domain})
	if err != nil {
		return nil, err
	}
	sw := &Swarm{Dir: run.P.Dir, RunID: st.RunID, Title: st.Title, Status: "idle", Started: now(), hub: h, run: run, lastEmt: map[string]time.Time{},
		Signals: map[string][]integrity.Signal{}, Grounding: map[string]integrity.Grounding{}, Plan: map[string]string{}}
	sw.save()
	h.mu.Lock()
	h.swarms[sw.Dir] = sw
	h.mu.Unlock()
	sw.post("engine", "engine", "Inquiry opened: "+st.Title)
	sw.provenance("person", "question", a.Question)
	if t, err := time.Parse(time.RFC3339, a.StartAt); err == nil && time.Until(t) > 30*time.Second {
		sw.mu.Lock()
		sw.StartAt, sw.Status = t.UTC().Format(time.RFC3339), "scheduled"
		sw.saveLocked()
		sw.mu.Unlock()
		sw.post("coordinator", "decision", "Scheduled to begin at "+t.Local().Format("2006-01-02 15:04")+" (idle-time start).")
		return sw, nil
	}
	h.Start(sw.Dir)
	return sw, nil
}

// Start (or resume) the swarm's work.
func (h *Hub) Start(dir string) error {
	sw, err := h.Get(dir)
	if err != nil {
		return err
	}
	sw.mu.Lock()
	if sw.cancel != nil {
		if sw.paused {
			sw.paused = false
			close(sw.resume)
			sw.Status = "running"
			sw.saveLocked()
		}
		sw.mu.Unlock()
		sw.emitSwarm()
		return nil
	}
	st, err := sw.run.Load()
	if err != nil {
		sw.mu.Unlock()
		return err
	}
	if st.Phase == "done" || st.Phase == "stopped" {
		sw.mu.Unlock()
		return fmt.Errorf("the run is %s", st.Phase)
	}
	ctx, cancel := context.WithCancel(context.Background())
	sw.cancel, sw.Status, sw.Error = cancel, "running", ""
	p := h.Settings().Parallel
	if p <= 0 {
		p = 4
	}
	if sw.Concurrency > 0 {
		p = sw.Concurrency
	}
	sw.lim = newLimiter(p)
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitSwarm()
	h.awakeCheck()
	go func() { sw.drive(ctx); h.awakeCheck() }()
	return nil
}

// Pause lets running agents finish and starts no new step until Start.
func (h *Hub) Pause(dir string) error {
	sw, err := h.Get(dir)
	if err != nil {
		return err
	}
	sw.mu.Lock()
	if sw.cancel != nil && !sw.paused {
		sw.paused, sw.resume, sw.Status = true, make(chan struct{}), "paused"
		sw.saveLocked()
	}
	sw.mu.Unlock()
	sw.emitSwarm()
	sw.post("coordinator", "decision", "Paused at the person's request: running agents finish, no new step starts.")
	return nil
}

// Stop ends the run: running agents are cancelled and the engine records the stop.
func (h *Hub) Stop(dir, reason string) error {
	sw, err := h.Get(dir)
	if err != nil {
		return err
	}
	if reason == "" {
		reason = "stopped by the person"
	}
	sw.mu.Lock()
	c := sw.cancel
	sw.mu.Unlock()
	if c != nil {
		c()
	}
	if err := sw.run.Stop(reason); err != nil && !engine.IsProtocol(err) {
		return err
	}
	sw.setStatus("stopped")
	sw.post("engine", "engine", "Run stopped: "+reason)
	return nil
}

// Post puts the person's message on the board. The coordinator reads it at its next decision;
// running native agents addressed by it (or "all") get it at their next step.
func (h *Hub) Post(dir, text, to string) error {
	sw, err := h.Get(dir)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	sw.mu.Lock()
	sw.Messages = append(sw.Messages, text)
	var targets []*Member
	for _, m := range sw.Members {
		if m.Status == "running" && m.inbox != nil && (to == "all" || to == m.ID) {
			targets = append(targets, m)
		}
	}
	sw.mu.Unlock()
	for _, m := range targets {
		select {
		case m.inbox <- text:
		default:
		}
	}
	sw.mu.Lock()
	p := Post{ID: len(sw.Board) + 1, At: now(), From: "you", To: to, Kind: "person", Text: text}
	sw.Board = append(sw.Board, p)
	sw.saveLocked()
	sw.mu.Unlock()
	sw.hub.emit("post", map[string]any{"dir": sw.Dir, "post": p})
	sw.provenance("person", "message", text)
	return nil
}

// Snapshot is everything the front end shows about a run.
type Snapshot struct {
	Swarm  *Swarm          `json:"swarm"`
	Engine *engine.Summary `json:"engine"`
	Chain  map[string]int  `json:"chain"`
}

func (h *Hub) Snapshot(dir string) (*Snapshot, error) {
	sw, err := h.Get(dir)
	if err != nil {
		return nil, err
	}
	sum, err := sw.run.Summary()
	if err != nil {
		return nil, err
	}
	n, broken := VerifyProvenance(dir)
	sw.mu.Lock()
	b, err := json.Marshal(sw)
	sw.mu.Unlock()
	if err != nil {
		return nil, err
	}
	cp := &Swarm{}
	if err := json.Unmarshal(b, cp); err != nil {
		return nil, err
	}
	return &Snapshot{Swarm: cp, Engine: sum, Chain: map[string]int{"entries": n, "broken": broken}}, nil
}

// ReadFile reads a file of the run for the front end (inside the run directory only).
func (h *Hub) ReadFile(dir, path string) (string, error) {
	if _, err := h.Get(dir); err != nil {
		return "", err
	}
	p := filepath.Clean(path)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	rel, err := filepath.Rel(dir, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("outside the run")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if len(b) > 4<<20 {
		b = b[:4<<20]
	}
	return string(b), nil
}

// ---------- model choice ----------

var tierScore = map[string]float64{"frontier": 3, "strong": 2, "fast": 1}

var deepRoles = map[string]bool{"investigator": true, "solo_verifier": true, "cross_verifier": true, "lemma_verifier": true, "final_auditor": true, "orchestrator": true, "writer": true}

// pick is the fallback when the orchestrator named no usable model: tiers from the catalog for the
// role's depth, the run's own outcomes, and a different vendor from `avoidVendor` (independent
// review, as in SieveSci's role advisor).
func (sw *Swarm) pick(role, avoidVendor string, used map[string]int) string {
	st, _ := sw.run.Load()
	if st != nil {
		if p := st.Config.SingleModel; p != "" {
			return p
		}
		if p := st.Config.Pins[role]; p != "" {
			return p
		}
	}
	priority := "balanced"
	var stats map[string]map[string]map[string]int
	if st != nil {
		priority = st.Config.Priority
		rec, _ := sw.run.Record()
		stats = engine.ModelStats(st, rec)
	}
	best, bestScore := "", -1e9
	for _, m := range sw.models {
		if strings.Contains(strings.ToLower(m.Model+m.Display), "orchestrator") || strings.Contains(strings.ToLower(m.Model), "argon") {
			continue // catalog advice: not single models / being retired
		}
		t := tierScore[m.Tier]
		if t == 0 {
			t = 1.5
		}
		var sc float64
		if deepRoles[role] {
			sc = t * 2
			if priority == "economy" {
				sc = t
			}
		} else {
			sc = 4 - t
			if priority == "quality" {
				sc = t
			}
		}
		// Thinking level in the id (agy): deep roles prefer high, cheap roles low.
		id := strings.ToLower(m.Model)
		switch {
		case strings.HasSuffix(id, "-xhigh") || strings.HasSuffix(id, "-high"):
			if deepRoles[role] {
				sc += 0.4
			} else {
				sc -= 0.4
			}
		case strings.HasSuffix(id, "-low"):
			if deepRoles[role] {
				sc -= 0.6
			} else {
				sc += 0.3
			}
		}
		if avoidVendor != "" && m.Vendor != "" && m.Vendor != avoidVendor {
			sc += 0.8
		}
		if s := stats[m.Ref]; s != nil {
			if r := s["investigator"]; r != nil && role == "investigator" {
				sc += 0.5*float64(r["accepted"]) - 0.4*float64(r["no_draft"])
			}
			for _, r := range s {
				sc -= 0.3 * float64(r["missed"])
			}
		}
		sc -= 0.35 * float64(used[m.Ref]) // spread work over models
		if strings.HasSuffix(m.Model, "default") {
			sc -= 0.2
		}
		if sc > bestScore {
			best, bestScore = m.Ref, sc
		}
	}
	return best
}

func (sw *Swarm) vendorOf(ref string) string {
	for _, m := range sw.models {
		if m.Ref == ref {
			return m.Vendor
		}
	}
	return ""
}

func (sw *Swarm) available(ref string) bool {
	if ref == "" {
		return false
	}
	for _, m := range sw.models {
		if m.Ref == ref {
			return true
		}
	}
	return false
}

// model resolves the model for an assignment: pins first, then the coordinator's plan, then the
// fallback picker.
func (sw *Swarm) model(role, assignment, avoidVendor string, used map[string]int) string {
	st, _ := sw.run.Load()
	if st != nil {
		if st.Config.SingleModel != "" {
			return st.Config.SingleModel
		}
		if p := st.Config.Pins[role]; p != "" {
			return p
		}
	}
	sw.mu.Lock()
	ref := sw.Plan[assignment]
	if ref == "" {
		ref = sw.Plan[role]
	}
	sw.mu.Unlock()
	if sw.available(ref) {
		return ref
	}
	return sw.pick(role, avoidVendor, used)
}

func (sw *Swarm) refreshModels(ctx context.Context) {
	all := discoverModels(ctx)
	allowed := map[string]bool{}
	for _, k := range sw.hub.Settings().Kernels {
		allowed[k] = true
	}
	var out []agent.ModelOption
	for _, m := range all {
		if len(allowed) == 0 || allowed[m.Kernel] {
			out = append(out, m)
		}
	}
	sw.mu.Lock()
	sw.models = out
	sw.mu.Unlock()
}
