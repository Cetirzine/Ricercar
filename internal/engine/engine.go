// Package engine is the Ricercar state engine: the record, the verified ledger, rounds and the
// consolidation stage of "Cogentic: Multi-Agent Orchestration for Automated Proof Discovery"
// (arXiv:2609.40324, Sec. 2), generalized from proofs to any scientific result.
//
// The engine holds no scientific opinion. It only enforces the protocol:
//   - a round is planned (directions + investigator slots); each slot gets its own briefing,
//   - every candidate is read by a solo verifier and, with the round's other candidates, by a
//     cross verifier; a candidate is accepted only when it passes both (Sec. 2.2),
//   - a computational candidate (one that ships code, data or a reproduction command) passes a
//     verifier only if that verifier re-ran or re-implemented it and the result matched
//     ("computational verification", after SieveSci's blind verifier),
//   - the record pools attempts by direction, with method and the objection they failed on,
//   - fragments go to the ledger only after an auditor restates them and an isolated verifier
//     passes them; dead ends are written down only with verified evidence (Sec. 2.3),
//   - the process advisor runs after every round before the next one opens (Sec. 2.4),
//   - consolidation: comparator -> formal writer -> final audit (Sec. 2.5).
//
// State lives in plain files under <workspace>/.ricercar/<run_id>/ in the same layout as the
// Cogentic-In-agy plugin (under .ricercar instead of .cogentic).
package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const Version = 2

// Direction kinds. The paper's four (claim, counterexample, repair, finalize) plus the kinds
// empirical and computational science need.
var DirectionKinds = []string{"claim", "counterexample", "repair", "finalize", "hypothesis", "experiment", "optimize", "replicate"}

// Domains the coordinator may assign a run; they only change wording and verifier checklists.
var Domains = []string{"mathematics", "computational", "empirical", "theoretical", "general"}

var Roles = []string{"orchestrator", "literature", "summarizer", "investigator", "solo_verifier", "cross_verifier",
	"auditor", "lemma_verifier", "advisor", "comparator", "writer", "final_auditor", "narrator"}

var Priorities = []string{"quality", "balanced", "economy"}

// Error is a protocol error: the request broke a rule of the protocol. Its message says which.
type Error struct{ Msg string }

func (e *Error) Error() string { return "[ricercar] " + e.Msg }

func fail(format string, a ...any) error { return &Error{Msg: fmt.Sprintf(format, a...)} }

// IsProtocol reports whether err is a protocol error (as opposed to an I/O failure).
func IsProtocol(err error) bool { var e *Error; return errors.As(err, &e) }

// ---------- state ----------

type Config struct {
	MaxRounds   int               `json:"max_rounds"`
	MaxProvers  int               `json:"max_provers"`
	BudgetCalls int               `json:"budget_calls"`
	Mode        string            `json:"mode"`
	Priority    string            `json:"priority"`
	Pins        map[string]string `json:"pins"`
	SingleModel string            `json:"single_model"`
	Domain      string            `json:"domain"`
}

type Assignment struct {
	Role       string `json:"role"`
	Model      string `json:"model"`
	Assignment string `json:"assignment,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Round      int    `json:"round"`
	At         string `json:"at"`
}

type Direction struct {
	ID          string   `json:"id"`
	Claim       string   `json:"claim"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"` // open | established | excluded
	OpenedRound int      `json:"opened_round"`
	Accepted    []string `json:"accepted,omitempty"`
	BestScore   *float64 `json:"best_score,omitempty"`
}

type Slot struct {
	ID            string   `json:"id"`
	DirectionID   string   `json:"direction_id"`
	Briefing      bool     `json:"briefing"`
	Draft         bool     `json:"draft"`
	Solo          string   `json:"solo,omitempty"`
	Abandoned     string   `json:"abandoned,omitempty"`
	TargetClaim   string   `json:"target_claim,omitempty"`
	Method        string   `json:"method,omitempty"`
	ClaimedStatus string   `json:"claimed_status,omitempty"`
	Computational bool     `json:"computational,omitempty"`
	Score         *float64 `json:"score,omitempty"`
}

type Round struct {
	N          int      `json:"n"`
	Status     string   `json:"status"` // open | closed
	Opened     string   `json:"opened"`
	Closed     string   `json:"closed,omitempty"`
	Note       string   `json:"note,omitempty"`
	Directions []string `json:"directions"`
	Slots      []*Slot  `json:"slots"`
	Cross      bool     `json:"cross"`
	AuditDone  bool     `json:"audit_done"`
	Accepted   []string `json:"accepted"`
}

type Audit struct {
	Version    int         `json:"version"`
	Verdict    string      `json:"verdict"`
	Objections []Objection `json:"objections"`
	At         string      `json:"at"`
}

type Final struct {
	Choice     *Choice     `json:"choice"`
	Manuscript *Manuscript `json:"manuscript"`
	Audits     []Audit     `json:"audits"`
}

type Choice struct {
	SlotID    string `json:"slot_id"`
	Round     int    `json:"round"`
	DraftPath string `json:"draft_path"`
	Reason    string `json:"reason"`
}

type Manuscript struct {
	Version int    `json:"version"`
	Path    string `json:"path"`
	At      string `json:"at"`
}

type State struct {
	Version             int            `json:"version"`
	RunID               string         `json:"run_id"`
	Title               string         `json:"title"`
	Created             string         `json:"created"`
	Updated             string         `json:"updated"`
	Config              Config         `json:"config"`
	Assignments         []Assignment   `json:"assignments"`
	CallsByModel        map[string]int `json:"calls_by_model"`
	Phase               string         `json:"phase"` // literature -> rounds -> consolidation -> done | stopped
	CallsUsed           int            `json:"calls_used"`
	CallsByRole         map[string]int `json:"calls_by_role"`
	Directions          []*Direction   `json:"directions"`
	Rounds              []*Round       `json:"rounds"`
	InstructionsVersion int            `json:"instructions_version"`
	Final               Final          `json:"final"`
	StopReason          string         `json:"stop_reason,omitempty"`
	// Pairwise wins between directions from the cross verifiers' rankings (Bradley–Terry input).
	Duels map[string]map[string]float64 `json:"duels,omitempty"`
}

type Objection struct {
	Location string `json:"location"`
	Issue    string `json:"issue"`
	Severity string `json:"severity"` // fatal | major | minor
	By       string `json:"by,omitempty"`
}

type Fragment struct {
	Statement string `json:"statement"`
	Location  string `json:"location"`
	SlotID    string `json:"slot_id,omitempty"`
}

// Reproduction is what a verifier reports about re-running a computational candidate.
type Reproduction struct {
	Attempted bool   `json:"attempted"`
	Matched   bool   `json:"matched"`
	Method    string `json:"method,omitempty"` // rerun | reimplemented | independent-data
	Notes     string `json:"notes,omitempty"`
}

type SoloVerdict struct {
	Verdict            string        `json:"verdict"`
	Objections         []Objection   `json:"objections"`
	ConfirmedFragments []Fragment    `json:"confirmed_fragments"`
	CitationsChecked   []string      `json:"citations_checked"`
	Reproduction       *Reproduction `json:"reproduction,omitempty"`
	Checklist          []string      `json:"checklist,omitempty"`
	At                 string        `json:"at"`
}

type CrossEntry struct {
	SlotID             string        `json:"slot_id"`
	Verdict            string        `json:"verdict"`
	Objections         []Objection   `json:"objections"`
	ConfirmedFragments []Fragment    `json:"confirmed_fragments"`
	Reproduction       *Reproduction `json:"reproduction,omitempty"`
}

type CrossVerdict struct {
	Verdicts         []CrossEntry `json:"verdicts"`
	SharedBlindSpots []string     `json:"shared_blind_spots"`
	Ranking          []string     `json:"ranking"`
	At               string       `json:"at"`
}

type Lemma struct {
	ID         string      `json:"id"`
	Statement  string      `json:"statement"`
	DependsOn  []string    `json:"depends_on"`
	SourceSlot string      `json:"source_slot"`
	Round      int         `json:"round"`
	Status     string      `json:"status"` // pending | verified | rejected
	Path       string      `json:"path"`
	Objections []Objection `json:"objections,omitempty"`
	VerifiedAt string      `json:"verified_at,omitempty"`
}

type Excluded struct {
	ID          string `json:"id"`
	Claim       string `json:"claim"`
	Reason      string `json:"reason"`
	Evidence    string `json:"evidence"`
	DirectionID string `json:"direction_id"`
	At          string `json:"at"`
}

type Ledger struct {
	Lemmas   []*Lemma    `json:"lemmas"`
	Excluded []*Excluded `json:"excluded"`
}

// RecordEntry is one attempt in record.jsonl.
type RecordEntry struct {
	Round         int         `json:"round"`
	Slot          string      `json:"slot"`
	DirectionID   string      `json:"direction_id"`
	TargetClaim   string      `json:"target_claim,omitempty"`
	Method        string      `json:"method,omitempty"`
	ClaimedStatus string      `json:"claimed_status,omitempty"`
	ProverModel   string      `json:"prover_model"`
	SoloModel     string      `json:"solo_model,omitempty"`
	CrossModel    string      `json:"cross_model,omitempty"`
	Solo          string      `json:"solo,omitempty"`
	Cross         string      `json:"cross,omitempty"`
	Outcome       string      `json:"outcome"` // accepted | rejected | no_draft
	Reason        string      `json:"reason,omitempty"`
	Objections    []Objection `json:"objections,omitempty"`
	DraftPath     string      `json:"draft_path,omitempty"`
	Score         *float64    `json:"score,omitempty"`
}

// ---------- files ----------

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func writeAtomic(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	tmp := fmt.Sprintf("%s.%d.%s.tmp", file, os.Getpid(), hex.EncodeToString(b))
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	var err error
	for i := 0; i < 100; i++ { // Windows reports a file another process has open as EPERM/EACCES
		if err = os.Rename(tmp, file); err == nil {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return err
}

func writeJSON(file string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(file, append(b, '\n'))
}

func readJSON(file string, v any) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func appendJSONL(file string, v any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

func readRecordFile(file string) ([]RecordEntry, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []RecordEntry
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var e RecordEntry
		if json.Unmarshal([]byte(l), &e) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// Paths of one run.
type Paths struct{ Dir string }

func (p Paths) State() string        { return filepath.Join(p.Dir, "state.json") }
func (p Paths) Problem() string      { return filepath.Join(p.Dir, "problem.md") }
func (p Paths) Record() string       { return filepath.Join(p.Dir, "record.jsonl") }
func (p Paths) Ledger() string       { return filepath.Join(p.Dir, "ledger.json") }
func (p Paths) Log() string          { return filepath.Join(p.Dir, "log.jsonl") }
func (p Paths) Instructions() string { return filepath.Join(p.Dir, "instructions.md") }
func (p Paths) LitDir() string       { return filepath.Join(p.Dir, "literature") }
func (p Paths) Round(n int) string   { return filepath.Join(p.Dir, "rounds", fmt.Sprintf("r%d", n)) }
func (p Paths) Briefing(n int, slot string) string {
	return filepath.Join(p.Round(n), "briefings", slot+".md")
}
func (p Paths) Draft(n int, slot string) string {
	return filepath.Join(p.Round(n), "drafts", slot+".md")
}
func (p Paths) Solo(n int, slot string) string {
	return filepath.Join(p.Round(n), "verdicts", slot+".solo.json")
}
func (p Paths) Cross(n int) string     { return filepath.Join(p.Round(n), "verdicts", "cross.json") }
func (p Paths) Lemma(id string) string { return filepath.Join(p.Dir, "ledger", id+".md") }
func (p Paths) FinalDir() string       { return filepath.Join(p.Dir, "final") }
func (p Paths) Manuscript() string     { return filepath.Join(p.Dir, "final", "manuscript.md") }
func (p Paths) Agents() string         { return filepath.Join(p.Dir, "agents") }

// ---------- the run ----------

// Run is one Ricercar run on disk. All mutations take an in-process mutex and a directory lock
// (mkdir is atomic everywhere), so other processes, e.g. the agy plugin, can share the run.
type Run struct {
	P  Paths
	mu sync.Mutex
}

var runs sync.Map // dir -> *Run

// Open returns the run at dir.
func Open(dir string) (*Run, error) {
	if !filepath.IsAbs(dir) {
		return nil, fail("run_dir must be an absolute path")
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json")); err != nil {
		return nil, fail("no Ricercar run at %s", dir)
	}
	r, _ := runs.LoadOrStore(dir, &Run{P: Paths{Dir: dir}})
	return r.(*Run), nil
}

func (r *Run) lock() (func(), error) {
	r.mu.Lock()
	lock := filepath.Join(r.P.Dir, ".lock")
	deadline := time.Now().Add(20 * time.Second)
	for {
		err := os.Mkdir(lock, 0o755)
		if err == nil {
			break
		}
		if st, e := os.Stat(lock); e == nil && time.Since(st.ModTime()) > 30*time.Second {
			_ = os.RemoveAll(lock)
			continue
		}
		if time.Now().After(deadline) {
			r.mu.Unlock()
			return nil, fail("the run is locked by another agent; try again")
		}
		time.Sleep(40 * time.Millisecond)
	}
	return func() { _ = os.RemoveAll(lock); r.mu.Unlock() }, nil
}

func (r *Run) Load() (*State, error) {
	var st State
	if err := readJSON(r.P.State(), &st); err != nil {
		return nil, err
	}
	if st.CallsByModel == nil {
		st.CallsByModel = map[string]int{}
	}
	if st.CallsByRole == nil {
		st.CallsByRole = map[string]int{}
	}
	if st.Config.Pins == nil {
		st.Config.Pins = map[string]string{}
	}
	if st.Duels == nil {
		st.Duels = map[string]map[string]float64{}
	}
	return &st, nil
}

func (r *Run) save(st *State) error { st.Updated = now(); return writeJSON(r.P.State(), st) }

func (r *Run) LoadLedger() (*Ledger, error) {
	var l Ledger
	if err := readJSON(r.P.Ledger(), &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func (r *Run) Record() ([]RecordEntry, error) { return readRecordFile(r.P.Record()) }

// Log appends an event to log.jsonl.
func (r *Run) Log(event string, data map[string]any) {
	m := map[string]any{"t": now(), "event": event}
	for k, v := range data {
		m[k] = v
	}
	_ = appendJSONL(r.P.Log(), m)
}

// mutate runs fn under the lock with the loaded state, saving it if fn succeeds.
func (r *Run) mutate(fn func(st *State) error) error {
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	st, err := r.Load()
	if err != nil {
		return err
	}
	if err := fn(st); err != nil {
		return err
	}
	return r.save(st)
}

func currentRound(st *State) *Round {
	if len(st.Rounds) == 0 {
		return nil
	}
	return st.Rounds[len(st.Rounds)-1]
}

func findSlot(st *State, id string) (*Round, *Slot, error) {
	rd := currentRound(st)
	if rd == nil || rd.Status != "open" {
		return nil, nil, fail("no round is open")
	}
	for _, s := range rd.Slots {
		if s.ID == id {
			return rd, s, nil
		}
	}
	ids := make([]string, len(rd.Slots))
	for i, s := range rd.Slots {
		ids[i] = s.ID
	}
	return nil, nil, fail("slot %s is not in round %d; slots are %s", id, rd.N, strings.Join(ids, ", "))
}

func requirePhase(st *State, phases ...string) error {
	if !slices.Contains(phases, st.Phase) {
		return fail("this step is not allowed in phase %q (allowed: %s)", st.Phase, strings.Join(phases, ", "))
	}
	return nil
}

func (st *State) direction(id string) *Direction {
	for _, d := range st.Directions {
		if d.ID == id {
			return d
		}
	}
	return nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		return "inquiry"
	}
	return s
}

func clampInt(v, dflt, lo, hi int, name string) (int, error) {
	if v == 0 {
		return dflt, nil
	}
	if v < lo || v > hi {
		return 0, fail("%s must be an integer in [%d, %d]", name, lo, hi)
	}
	return v, nil
}

func oneOf(v, name string, options []string) error {
	if !slices.Contains(options, v) {
		return fail("%s must be one of %s", name, strings.Join(options, ", "))
	}
	return nil
}

func need(v, name string, max int) error {
	if strings.TrimSpace(v) == "" {
		return fail("%s is required", name)
	}
	if max > 0 && len(v) > max {
		return fail("%s is longer than %d characters", name, max)
	}
	return nil
}

// ---------- init ----------

type InitArgs struct {
	Workspace   string            `json:"workspace"`
	Problem     string            `json:"problem"`
	Title       string            `json:"title,omitempty"`
	MaxRounds   int               `json:"max_rounds,omitempty"`
	MaxProvers  int               `json:"max_provers,omitempty"`
	BudgetCalls int               `json:"budget_calls,omitempty"`
	Priority    string            `json:"priority,omitempty"`
	Pins        map[string]string `json:"pins,omitempty"`
	SingleModel string            `json:"single_model,omitempty"`
	Domain      string            `json:"domain,omitempty"`
}

// Init creates a run for one problem.
func Init(a InitArgs) (*Run, *State, error) {
	if !filepath.IsAbs(a.Workspace) {
		return nil, nil, fail("workspace must be an absolute path")
	}
	if err := need(a.Problem, "problem", 2_000_000); err != nil {
		return nil, nil, err
	}
	title := strings.TrimSpace(a.Title)
	if title == "" {
		title = strings.SplitN(strings.TrimSpace(a.Problem), "\n", 2)[0]
		if r := []rune(title); len(r) > 80 {
			title = string(r[:80]) + "…"
		}
	}
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	id := time.Now().Format("2006-01-02") + "-" + slug(title) + "-" + hex.EncodeToString(b)
	dir := filepath.Join(a.Workspace, ".ricercar", id)
	for _, d := range []string{"literature", "ledger", "agents"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, nil, err
		}
	}
	var err error
	cfg := Config{Mode: "swarm", Pins: map[string]string{}, SingleModel: a.SingleModel}
	if cfg.MaxRounds, err = clampInt(a.MaxRounds, 8, 1, 200, "max_rounds"); err != nil {
		return nil, nil, err
	}
	if cfg.MaxProvers, err = clampInt(a.MaxProvers, 6, 1, 64, "max_provers"); err != nil {
		return nil, nil, err
	}
	if cfg.BudgetCalls, err = clampInt(a.BudgetCalls, 400, 10, 100000, "budget_calls"); err != nil {
		return nil, nil, err
	}
	cfg.Priority = a.Priority
	if cfg.Priority == "" {
		cfg.Priority = "balanced"
	}
	if err := oneOf(cfg.Priority, "priority", Priorities); err != nil {
		return nil, nil, err
	}
	cfg.Domain = a.Domain
	if cfg.Domain == "" {
		cfg.Domain = "general"
	}
	if err := oneOf(cfg.Domain, "domain", Domains); err != nil {
		return nil, nil, err
	}
	for role, m := range a.Pins {
		if !slices.Contains(Roles, role) {
			return nil, nil, fail("unknown role %s", role)
		}
		cfg.Pins[role] = m
	}
	st := &State{Version: Version, RunID: id, Title: title, Created: now(), Config: cfg, Phase: "literature",
		CallsByModel: map[string]int{}, CallsByRole: map[string]int{}, Duels: map[string]map[string]float64{},
		Assignments: []Assignment{}, Directions: []*Direction{}, Rounds: []*Round{}, Final: Final{Audits: []Audit{}}}
	r := &Run{P: Paths{Dir: dir}}
	runs.Store(dir, r)
	if err := writeAtomic(r.P.Problem(), []byte("# Problem\n\n"+a.Problem+"\n")); err != nil {
		return nil, nil, err
	}
	if err := writeJSON(r.P.Ledger(), Ledger{Lemmas: []*Lemma{}, Excluded: []*Excluded{}}); err != nil {
		return nil, nil, err
	}
	_ = writeAtomic(r.P.Instructions(), []byte("# Standing instructions\n\n(none yet: the process advisor writes these at the end of each round)\n"))
	if err := r.save(st); err != nil {
		return nil, nil, err
	}
	r.Log("init", map[string]any{"title": title, "config": cfg})
	return r, st, nil
}

// Problem returns the problem text.
func (r *Run) Problem() string {
	b, _ := os.ReadFile(r.P.Problem())
	return strings.TrimSpace(strings.TrimPrefix(string(b), "# Problem"))
}

// ---------- budget, models, limits ----------

func requiredModel(st *State, role string) string {
	if st.Config.SingleModel != "" {
		return st.Config.SingleModel
	}
	return st.Config.Pins[role]
}

// RequiredModel is the model the user pinned for role ("" if the coordinator chooses).
func (r *Run) RequiredModel(role string) string {
	st, err := r.Load()
	if err != nil {
		return ""
	}
	return requiredModel(st, role)
}

type ChargeArgs struct {
	Role, Model, Assignment, Reason string
	Calls                           int
}

// Charge records one agent started: its role, model, assignment and why that model.
func (r *Run) Charge(a ChargeArgs) (used, budget int, err error) {
	err = r.mutate(func(st *State) error {
		if a.Calls == 0 {
			a.Calls = 1
		}
		if req := requiredModel(st, a.Role); req != "" && a.Model != "" && a.Model != req {
			return fail("the user pinned %s to %s", a.Role, req)
		}
		st.CallsUsed += a.Calls
		st.CallsByRole[a.Role] += a.Calls
		if a.Model != "" {
			st.CallsByModel[a.Model] += a.Calls
			st.Assignments = append(st.Assignments, Assignment{Role: a.Role, Model: a.Model, Assignment: a.Assignment,
				Reason: a.Reason, Round: len(st.Rounds), At: now()})
		}
		used, budget = st.CallsUsed, st.Config.BudgetCalls
		return nil
	})
	return
}

type LimitArgs struct {
	BudgetCalls, MaxRounds, MaxProvers int
	Priority, Domain, Reason           string
}

// SetLimits resizes the run (the coordinator sizes it from the problem and the quota it sees).
func (r *Run) SetLimits(a LimitArgs) error {
	if err := need(a.Reason, "reason", 2000); err != nil {
		return err
	}
	return r.mutate(func(st *State) error {
		if st.Phase == "done" || st.Phase == "stopped" {
			return fail("the run is %s", st.Phase)
		}
		c := &st.Config
		before := *c
		if a.BudgetCalls != 0 {
			if a.BudgetCalls < max(10, st.CallsUsed) || a.BudgetCalls > 100000 {
				return fail("budget_calls must be in [%d, 100000]", max(10, st.CallsUsed))
			}
			c.BudgetCalls = a.BudgetCalls
		}
		if a.MaxRounds != 0 {
			if a.MaxRounds < max(1, len(st.Rounds)) || a.MaxRounds > 200 {
				return fail("max_rounds must be in [%d, 200]", max(1, len(st.Rounds)))
			}
			c.MaxRounds = a.MaxRounds
		}
		if a.MaxProvers != 0 {
			if a.MaxProvers < 1 || a.MaxProvers > 64 {
				return fail("max_provers must be in [1, 64]")
			}
			c.MaxProvers = a.MaxProvers
		}
		if a.Priority != "" {
			if err := oneOf(a.Priority, "priority", Priorities); err != nil {
				return err
			}
			c.Priority = a.Priority
		}
		if a.Domain != "" {
			if err := oneOf(a.Domain, "domain", Domains); err != nil {
				return err
			}
			c.Domain = a.Domain
		}
		r.Log("limits", map[string]any{"before": before, "after": *c, "reason": a.Reason})
		return nil
	})
}

// AssignedModel is the model last charged for role on assignment ("" if unknown).
func AssignedModel(st *State, role, assignment string, round int) string {
	for i := len(st.Assignments) - 1; i >= 0; i-- {
		a := st.Assignments[i]
		if a.Role == role && a.Assignment == assignment {
			return a.Model
		}
	}
	if round > 0 {
		for i := len(st.Assignments) - 1; i >= 0; i-- {
			a := st.Assignments[i]
			if a.Role == role && a.Round == round {
				return a.Model
			}
		}
	}
	return ""
}

// ModelStats are per-model outcomes so far, for the coordinator's model choices.
func ModelStats(st *State, record []RecordEntry) map[string]map[string]map[string]int {
	by := map[string]map[string]map[string]int{}
	bump := func(model, role, key string) {
		if model == "" {
			return
		}
		if by[model] == nil {
			by[model] = map[string]map[string]int{}
		}
		if by[model][role] == nil {
			by[model][role] = map[string]int{}
		}
		by[model][role][key]++
	}
	for _, a := range st.Assignments {
		bump(a.Model, a.Role, "started")
	}
	for _, e := range record {
		if e.Outcome == "no_draft" {
			bump(e.ProverModel, "investigator", "no_draft")
			continue
		}
		if e.Outcome == "accepted" {
			bump(e.ProverModel, "investigator", "accepted")
		} else {
			bump(e.ProverModel, "investigator", "rejected")
		}
		hard := func(by string) bool {
			for _, o := range e.Objections {
				if o.By == by && o.Severity != "minor" {
					return true
				}
			}
			return false
		}
		// A verifier "missed" when it passed a candidate the other verifier failed on a hard objection.
		if e.Solo == "pass" && e.Cross == "fail" && hard("cross") {
			bump(e.SoloModel, "solo_verifier", "missed")
		}
		if e.Cross == "pass" && e.Solo == "fail" && hard("solo") {
			bump(e.CrossModel, "cross_verifier", "missed")
		}
		if e.Solo == "fail" {
			bump(e.SoloModel, "solo_verifier", "failed_draft")
		}
		if e.Cross == "fail" {
			bump(e.CrossModel, "cross_verifier", "failed_draft")
		}
	}
	return by
}

// ---------- literature ----------

// AddLiterature saves a survey note.
func (r *Run) AddLiterature(title, content string, sources []string, reviewer string) (string, error) {
	if err := need(title, "title", 200); err != nil {
		return "", err
	}
	if err := need(content, "content", 0); err != nil {
		return "", err
	}
	var file string
	err := r.mutate(func(st *State) error {
		if err := requirePhase(st, "literature", "rounds"); err != nil {
			return err
		}
		entries, _ := os.ReadDir(r.P.LitDir())
		n := 1
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".md") {
				n++
			}
		}
		file = filepath.Join(r.P.LitDir(), fmt.Sprintf("%02d-%s.md", n, slug(title)))
		if reviewer == "" {
			reviewer = "literature reviewer"
		}
		var src strings.Builder
		for _, s := range sources {
			src.WriteString("- " + s + "\n")
		}
		body := fmt.Sprintf("# %s\n\n_Reviewer: %s · round %d_\n\n%s\n", title, reviewer, len(st.Rounds), content)
		if src.Len() > 0 {
			body += "\n## Sources\n\n" + src.String()
		}
		if err := writeAtomic(file, []byte(body)); err != nil {
			return err
		}
		r.Log("literature", map[string]any{"title": title, "file": file})
		return nil
	})
	return file, err
}

// ---------- rounds ----------

type DirectionSpec struct {
	ID      string `json:"id,omitempty"`
	Claim   string `json:"claim,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Provers int    `json:"provers,omitempty"`
}

type SlotInfo struct {
	SlotID       string `json:"slot_id"`
	DirectionID  string `json:"direction_id"`
	BriefingPath string `json:"briefing_path"`
	DraftPath    string `json:"draft_path"`
}

// OpenRound opens the next round with its directions and the number of slots for each.
func (r *Run) OpenRound(dirs []DirectionSpec, note string) (int, []SlotInfo, error) {
	var n int
	var infos []SlotInfo
	err := r.mutate(func(st *State) error {
		if err := requirePhase(st, "literature", "rounds"); err != nil {
			return err
		}
		ledger, err := r.LoadLedger()
		if err != nil {
			return err
		}
		if prev := currentRound(st); prev != nil {
			if prev.Status == "open" {
				return fail("round %d is still open; close it first", prev.N)
			}
			if !prev.AuditDone {
				return fail("the auditor has not processed round %d (propose lemmas, with an empty list if there is nothing to extract)", prev.N)
			}
			var pending []string
			for _, l := range ledger.Lemmas {
				if l.Status == "pending" && l.Round == prev.N {
					pending = append(pending, l.ID)
				}
			}
			if len(pending) > 0 {
				return fail("lemmas %s from round %d still await isolated verification", strings.Join(pending, ", "), prev.N)
			}
			if st.InstructionsVersion < prev.N {
				return fail("the process advisor has not reviewed round %d", prev.N)
			}
		}
		if len(st.Rounds) >= st.Config.MaxRounds {
			return fail("max_rounds (%d) reached; consolidate the best verified result or stop the run", st.Config.MaxRounds)
		}
		if st.CallsUsed >= st.Config.BudgetCalls {
			return fail("the call budget (%d) is spent; consolidate or stop", st.Config.BudgetCalls)
		}
		if len(dirs) == 0 {
			return fail("a round needs at least one direction")
		}
		excluded := map[string]bool{}
		for _, e := range ledger.Excluded {
			if e.DirectionID != "" {
				excluded[e.DirectionID] = true
			}
		}
		n = len(st.Rounds) + 1
		rd := &Round{N: n, Status: "open", Opened: now(), Note: note, Accepted: []string{}}
		for _, d := range dirs {
			var dir *Direction
			if d.ID != "" {
				dir = st.direction(d.ID)
				if dir == nil {
					return fail("unknown direction %s", d.ID)
				}
				if excluded[dir.ID] || dir.Status == "excluded" {
					return fail("direction %s is recorded as excluded in the ledger", dir.ID)
				}
				if d.Kind != "" {
					if err := oneOf(d.Kind, "kind", DirectionKinds); err != nil {
						return err
					}
					dir.Kind = d.Kind
				}
			} else {
				if err := need(d.Claim, "direction claim", 4000); err != nil {
					return err
				}
				kind := d.Kind
				if kind == "" {
					kind = "claim"
				}
				if err := oneOf(kind, "kind", DirectionKinds); err != nil {
					return err
				}
				dir = &Direction{ID: fmt.Sprintf("d%d", len(st.Directions)+1), Claim: d.Claim, Kind: kind, Status: "open", OpenedRound: n}
				st.Directions = append(st.Directions, dir)
			}
			k := d.Provers
			if k == 0 {
				k = 1
			}
			if k < 1 || k > 64 {
				return fail("provers must be in [1, 64]")
			}
			for i := 1; i <= k; i++ {
				id := fmt.Sprintf("r%d-%s-p%d", n, dir.ID, i)
				rd.Slots = append(rd.Slots, &Slot{ID: id, DirectionID: dir.ID})
				infos = append(infos, SlotInfo{SlotID: id, DirectionID: dir.ID, BriefingPath: r.P.Briefing(n, id), DraftPath: r.P.Draft(n, id)})
			}
			if !slices.Contains(rd.Directions, dir.ID) {
				rd.Directions = append(rd.Directions, dir.ID)
			}
		}
		if len(rd.Slots) > st.Config.MaxProvers {
			return fail("%d investigator slots exceed max_provers (%d)", len(rd.Slots), st.Config.MaxProvers)
		}
		st.Rounds = append(st.Rounds, rd)
		st.Phase = "rounds"
		for _, sub := range []string{"briefings", "drafts", "verdicts"} {
			_ = os.MkdirAll(filepath.Join(r.P.Round(n), sub), 0o755)
		}
		r.Log("open_round", map[string]any{"round": n, "directions": rd.Directions, "slots": len(rd.Slots), "note": note})
		return nil
	})
	return n, infos, err
}

// SubmitBriefing writes the briefing for one slot.
func (r *Run) SubmitBriefing(slotID, briefing string) (string, error) {
	if err := need(briefing, "briefing", 0); err != nil {
		return "", err
	}
	var file string
	err := r.mutate(func(st *State) error {
		rd, s, err := findSlot(st, slotID)
		if err != nil {
			return err
		}
		if s.Draft {
			return fail("slot %s already has a candidate", s.ID)
		}
		d := st.direction(s.DirectionID)
		file = r.P.Briefing(rd.N, s.ID)
		if err := writeAtomic(file, []byte(fmt.Sprintf("# Briefing for %s\n\n**Direction %s (%s):** %s\n\n%s\n", s.ID, d.ID, d.Kind, d.Claim, briefing))); err != nil {
			return err
		}
		s.Briefing = true
		r.Log("briefing", map[string]any{"round": rd.N, "slot": s.ID})
		return nil
	})
	return file, err
}

type DraftArgs struct {
	SlotID      string   `json:"slot_id"`
	TargetClaim string   `json:"target_claim"`
	Method      string   `json:"method"`
	Body        string   `json:"body"`
	Status      string   `json:"status,omitempty"`    // complete | partial | counterexample | gave_up
	Artifacts   []string `json:"artifacts,omitempty"` // code / data / figures, absolute paths
	Reproduce   string   `json:"reproduce,omitempty"` // a command that reproduces the computation
	Score       *float64 `json:"score,omitempty"`     // for optimize directions: the evaluator's number
}

var DraftStatuses = []string{"complete", "partial", "counterexample", "gave_up"}

// SubmitDraft records the slot's candidate: a proof, an analysis, a counterexample, or honest
// partial progress.
func (r *Run) SubmitDraft(a DraftArgs) (string, error) {
	if err := need(a.TargetClaim, "target_claim", 8000); err != nil {
		return "", err
	}
	if err := need(a.Method, "method", 4000); err != nil {
		return "", err
	}
	if err := need(a.Body, "body", 0); err != nil {
		return "", err
	}
	if a.Status == "" {
		a.Status = "complete"
	}
	if err := oneOf(a.Status, "status", DraftStatuses); err != nil {
		return "", err
	}
	var file string
	err := r.mutate(func(st *State) error {
		rd, s, err := findSlot(st, a.SlotID)
		if err != nil {
			return err
		}
		if !s.Briefing {
			return fail("slot %s has no briefing yet: investigators work from a summarizer's briefing", s.ID)
		}
		if s.Draft {
			return fail("slot %s already has a candidate; each slot produces one per round", s.ID)
		}
		if d := st.direction(s.DirectionID); d != nil && d.Kind == "optimize" && a.Score == nil && a.Status == "complete" {
			return fail("an optimize direction needs the evaluator's score")
		}
		file = r.P.Draft(rd.N, s.ID)
		var b strings.Builder
		fmt.Fprintf(&b, "# Candidate %s\n\n- Direction: %s\n- Status claimed by investigator: %s\n- Target claim: %s\n- Method: %s\n", s.ID, s.DirectionID, a.Status, a.TargetClaim, a.Method)
		if a.Score != nil {
			fmt.Fprintf(&b, "- Score: %g\n", *a.Score)
		}
		if a.Reproduce != "" {
			fmt.Fprintf(&b, "- Reproduce: `%s`\n", a.Reproduce)
		}
		if len(a.Artifacts) > 0 {
			b.WriteString("- Artifacts:\n")
			for _, p := range a.Artifacts {
				b.WriteString("  - " + p + "\n")
			}
		}
		b.WriteString("\n---\n\n" + a.Body + "\n")
		if err := writeAtomic(file, []byte(b.String())); err != nil {
			return err
		}
		s.Draft, s.TargetClaim, s.Method, s.ClaimedStatus, s.Score = true, a.TargetClaim, a.Method, a.Status, a.Score
		s.Computational = len(a.Artifacts) > 0 || a.Reproduce != "" || a.Score != nil
		r.Log("draft", map[string]any{"round": rd.N, "slot": s.ID, "status": a.Status, "computational": s.Computational})
		return nil
	})
	return file, err
}

func normObjections(list []Objection) ([]Objection, error) {
	out := make([]Objection, 0, len(list))
	for i, o := range list {
		if strings.TrimSpace(o.Issue) == "" {
			return nil, fail("objection %d needs an issue", i+1)
		}
		if o.Severity == "" {
			o.Severity = "major"
		}
		if err := oneOf(o.Severity, "severity", []string{"fatal", "major", "minor"}); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

func checkVerdict(verdict string, objections []Objection, what string) error {
	if err := oneOf(verdict, "verdict", []string{"pass", "fail"}); err != nil {
		return err
	}
	if verdict == "fail" && len(objections) == 0 {
		return fail("a failing %s must state at least one objection", what)
	}
	if verdict == "pass" {
		for _, o := range objections {
			if o.Severity != "minor" {
				return fail("a passing %s may only carry minor objections", what)
			}
		}
	}
	return nil
}

func checkReproduction(s *Slot, verdict string, rep *Reproduction, who string) error {
	if !s.Computational || verdict != "pass" {
		return nil
	}
	if rep == nil || !rep.Attempted {
		return fail("%s is computational: a %s may pass it only after re-running or re-implementing it (reproduction.attempted)", s.ID, who)
	}
	if !rep.Matched {
		return fail("the %s's reproduction of %s did not match; that is a failing verdict", who, s.ID)
	}
	return nil
}

type SoloArgs struct {
	SlotID             string        `json:"slot_id"`
	Verdict            string        `json:"verdict"`
	Objections         []Objection   `json:"objections,omitempty"`
	ConfirmedFragments []Fragment    `json:"confirmed_fragments,omitempty"`
	CitationsChecked   []string      `json:"citations_checked,omitempty"`
	Reproduction       *Reproduction `json:"reproduction,omitempty"`
	Checklist          []string      `json:"checklist,omitempty"`
}

// SubmitSoloVerdict records the adversarial verdict on one candidate.
func (r *Run) SubmitSoloVerdict(a SoloArgs) error {
	obj, err := normObjections(a.Objections)
	if err != nil {
		return err
	}
	if err := checkVerdict(a.Verdict, obj, "verdict"); err != nil {
		return err
	}
	return r.mutate(func(st *State) error {
		rd, s, err := findSlot(st, a.SlotID)
		if err != nil {
			return err
		}
		if !s.Draft {
			return fail("slot %s has no candidate to verify", s.ID)
		}
		if s.Solo != "" {
			return fail("slot %s already has a solo verdict", s.ID)
		}
		if err := checkReproduction(s, a.Verdict, a.Reproduction, "solo verifier"); err != nil {
			return err
		}
		v := SoloVerdict{Verdict: a.Verdict, Objections: obj, ConfirmedFragments: nonNil(a.ConfirmedFragments),
			CitationsChecked: nonNil(a.CitationsChecked), Reproduction: a.Reproduction, Checklist: a.Checklist, At: now()}
		if err := writeJSON(r.P.Solo(rd.N, s.ID), v); err != nil {
			return err
		}
		s.Solo = a.Verdict
		r.Log("solo_verdict", map[string]any{"round": rd.N, "slot": s.ID, "verdict": a.Verdict, "objections": len(obj)})
		return nil
	})
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

type CrossArgs struct {
	Verdicts         []CrossEntry `json:"verdicts"`
	SharedBlindSpots []string     `json:"shared_blind_spots,omitempty"`
	Ranking          []string     `json:"ranking,omitempty"`
}

// SubmitCrossVerdict records one verdict per candidate after reading them side by side.
func (r *Run) SubmitCrossVerdict(a CrossArgs) error {
	return r.mutate(func(st *State) error {
		rd := currentRound(st)
		if rd == nil || rd.Status != "open" {
			return fail("no round is open")
		}
		if rd.Cross {
			return fail("round %d already has a cross verdict", rd.N)
		}
		var drafted []*Slot
		var missing []string
		for _, s := range rd.Slots {
			if s.Draft {
				drafted = append(drafted, s)
			} else if s.Abandoned == "" {
				missing = append(missing, s.ID)
			}
		}
		if len(missing) > 0 {
			return fail("candidates missing for %s; the cross verifier reads all of the round's candidates (abandon a slot whose investigator failed)", strings.Join(missing, ", "))
		}
		if len(drafted) == 0 {
			return fail("the round has no candidates")
		}
		by := map[string]CrossEntry{}
		for _, v := range a.Verdicts {
			var slot *Slot
			for _, s := range drafted {
				if s.ID == v.SlotID {
					slot = s
				}
			}
			if slot == nil {
				return fail("slot %s has no candidate in round %d", v.SlotID, rd.N)
			}
			obj, err := normObjections(v.Objections)
			if err != nil {
				return err
			}
			if err := checkVerdict(v.Verdict, obj, "cross verdict for "+v.SlotID); err != nil {
				return err
			}
			if err := checkReproduction(slot, v.Verdict, v.Reproduction, "cross verifier"); err != nil {
				return err
			}
			v.Objections, v.ConfirmedFragments = obj, nonNil(v.ConfirmedFragments)
			by[v.SlotID] = v
		}
		var unjudged []string
		for _, s := range drafted {
			if _, ok := by[s.ID]; !ok {
				unjudged = append(unjudged, s.ID)
			}
		}
		if len(unjudged) > 0 {
			return fail("the cross verdict must judge every candidate; missing %s", strings.Join(unjudged, ", "))
		}
		cv := CrossVerdict{SharedBlindSpots: nonNil(a.SharedBlindSpots), Ranking: nonNil(a.Ranking), At: now()}
		for _, s := range drafted {
			cv.Verdicts = append(cv.Verdicts, by[s.ID])
		}
		if err := writeJSON(r.P.Cross(rd.N), cv); err != nil {
			return err
		}
		rd.Cross = true
		recordDuels(st, rd, cv.Ranking)
		r.Log("cross_verdict", map[string]any{"round": rd.N, "ranking": cv.Ranking})
		return nil
	})
}

// recordDuels turns a cross verifier's ranking of slots into pairwise wins between their
// directions: the input of the Bradley–Terry strengths used for slot allocation.
func recordDuels(st *State, rd *Round, ranking []string) {
	dirOf := map[string]string{}
	for _, s := range rd.Slots {
		dirOf[s.ID] = s.DirectionID
	}
	var order []string
	for _, id := range ranking {
		if d, ok := dirOf[id]; ok {
			order = append(order, d)
		}
	}
	for i := range order {
		for j := i + 1; j < len(order); j++ {
			w, l := order[i], order[j]
			if w == l {
				continue
			}
			if st.Duels[w] == nil {
				st.Duels[w] = map[string]float64{}
			}
			st.Duels[w][l]++
		}
	}
}

// AbandonSlot gives up on a slot whose investigator produced nothing.
func (r *Run) AbandonSlot(slotID, reason string) error {
	if err := need(reason, "reason", 2000); err != nil {
		return err
	}
	return r.mutate(func(st *State) error {
		rd, s, err := findSlot(st, slotID)
		if err != nil {
			return err
		}
		if s.Draft {
			return fail("slot %s has a candidate; it must be verified, not abandoned", s.ID)
		}
		s.Abandoned = reason
		r.Log("abandon", map[string]any{"round": rd.N, "slot": s.ID, "reason": reason})
		return nil
	})
}

type CloseResult struct {
	Round     int        `json:"round"`
	Accepted  []string   `json:"accepted"`
	Fragments []Fragment `json:"fragments_for_auditor"`
	BlindSpot []string   `json:"shared_blind_spots"`
}

// CloseRound accepts exactly the candidates that passed both verifiers and writes the record.
func (r *Run) CloseRound() (*CloseResult, error) {
	res := &CloseResult{}
	err := r.mutate(func(st *State) error {
		rd := currentRound(st)
		if rd == nil || rd.Status != "open" {
			return fail("no round is open")
		}
		var drafted []*Slot
		for _, s := range rd.Slots {
			if s.Draft {
				drafted = append(drafted, s)
				if s.Solo == "" {
					return fail("solo verdict missing for %s", s.ID)
				}
			} else if s.Abandoned == "" {
				return fail("slot %s has no candidate (wait for it or abandon it)", s.ID)
			}
		}
		if len(drafted) > 0 && !rd.Cross {
			return fail("the cross verifier has not judged this round")
		}
		var cv CrossVerdict
		if len(drafted) > 0 {
			if err := readJSON(r.P.Cross(rd.N), &cv); err != nil {
				return err
			}
		}
		res.Round, res.BlindSpot = rd.N, nonNil(cv.SharedBlindSpots)
		accepted := []string{}
		for _, s := range rd.Slots {
			if !s.Draft {
				_ = appendJSONL(r.P.Record(), RecordEntry{Round: rd.N, Slot: s.ID, DirectionID: s.DirectionID,
					ProverModel: AssignedModel(st, "investigator", s.ID, 0), Outcome: "no_draft", Reason: s.Abandoned})
				continue
			}
			var solo SoloVerdict
			if err := readJSON(r.P.Solo(rd.N, s.ID), &solo); err != nil {
				return err
			}
			var ce CrossEntry
			for _, v := range cv.Verdicts {
				if v.SlotID == s.ID {
					ce = v
				}
			}
			ok := solo.Verdict == "pass" && ce.Verdict == "pass"
			if ok {
				accepted = append(accepted, s.ID)
			}
			var obj []Objection
			for _, o := range solo.Objections {
				o.By = "solo"
				obj = append(obj, o)
			}
			for _, o := range ce.Objections {
				o.By = "cross"
				obj = append(obj, o)
			}
			outcome := "rejected"
			if ok {
				outcome = "accepted"
			}
			_ = appendJSONL(r.P.Record(), RecordEntry{Round: rd.N, Slot: s.ID, DirectionID: s.DirectionID, TargetClaim: s.TargetClaim,
				Method: s.Method, ClaimedStatus: s.ClaimedStatus, ProverModel: AssignedModel(st, "investigator", s.ID, 0),
				SoloModel: AssignedModel(st, "solo_verifier", s.ID, 0), CrossModel: AssignedModel(st, "cross_verifier", fmt.Sprintf("r%d", rd.N), rd.N),
				Solo: solo.Verdict, Cross: ce.Verdict, Outcome: outcome, Objections: obj, DraftPath: r.P.Draft(rd.N, s.ID), Score: s.Score})
			for _, f := range append(solo.ConfirmedFragments, ce.ConfirmedFragments...) {
				f.SlotID = s.ID
				res.Fragments = append(res.Fragments, f)
			}
		}
		rd.Status, rd.Closed, rd.Accepted = "closed", now(), accepted
		for _, id := range accepted {
			for _, s := range rd.Slots {
				if s.ID != id {
					continue
				}
				d := st.direction(s.DirectionID)
				d.Status = "established"
				d.Accepted = append(d.Accepted, id)
				if s.Score != nil && (d.BestScore == nil || *s.Score > *d.BestScore) {
					v := *s.Score
					d.BestScore = &v
				}
			}
		}
		res.Accepted = accepted
		r.Log("close_round", map[string]any{"round": rd.N, "accepted": accepted, "fragments": len(res.Fragments), "shared_blind_spots": cv.SharedBlindSpots})
		return nil
	})
	return res, err
}

type LemmaSpec struct {
	Statement  string   `json:"statement"`
	Proof      string   `json:"proof"`
	SourceSlot string   `json:"source_slot,omitempty"`
	DependsOn  []string `json:"depends_on,omitempty"`
}

// ProposeLemmas records the auditor's self-contained restatements (pending isolated checks).
func (r *Run) ProposeLemmas(list []LemmaSpec) ([]string, error) {
	var ids []string
	err := r.mutate(func(st *State) error {
		rd := currentRound(st)
		if rd == nil || rd.Status != "closed" {
			return fail("lemmas are proposed after a round closes")
		}
		if rd.AuditDone {
			return fail("the auditor already processed round %d", rd.N)
		}
		ledger, err := r.LoadLedger()
		if err != nil {
			return err
		}
		for i, l := range list {
			if err := need(l.Statement, fmt.Sprintf("lemma %d statement", i+1), 20000); err != nil {
				return err
			}
			if err := need(l.Proof, fmt.Sprintf("lemma %d proof", i+1), 0); err != nil {
				return err
			}
			for _, dep := range l.DependsOn {
				ok := false
				for _, x := range ledger.Lemmas {
					if x.ID == dep && x.Status == "verified" {
						ok = true
					}
				}
				if !ok {
					return fail("lemma %d depends on %s, which is not a verified ledger lemma", i+1, dep)
				}
			}
			id := fmt.Sprintf("L%d", len(ledger.Lemmas)+1)
			deps := "nothing beyond the problem statement and cited literature"
			if len(l.DependsOn) > 0 {
				deps = strings.Join(l.DependsOn, ", ")
			}
			src := l.SourceSlot
			if src == "" {
				src = fmt.Sprintf("round %d", rd.N)
			}
			path := r.P.Lemma(id)
			if err := writeAtomic(path, []byte(fmt.Sprintf("# %s (pending isolated verification)\n\n**Statement.** %s\n\n**Depends on:** %s\n\n**Source:** %s\n\n**Proof.**\n\n%s\n", id, l.Statement, deps, src, l.Proof))); err != nil {
				return err
			}
			ledger.Lemmas = append(ledger.Lemmas, &Lemma{ID: id, Statement: l.Statement, DependsOn: nonNil(l.DependsOn), SourceSlot: l.SourceSlot, Round: rd.N, Status: "pending", Path: path})
			ids = append(ids, id)
		}
		rd.AuditDone = true
		if err := writeJSON(r.P.Ledger(), ledger); err != nil {
			return err
		}
		r.Log("propose_lemmas", map[string]any{"round": rd.N, "lemmas": ids})
		return nil
	})
	return ids, err
}

// LemmaVerdict records the isolated verdict on one pending lemma.
func (r *Run) LemmaVerdict(id, verdict string, objections []Objection) error {
	obj, err := normObjections(objections)
	if err != nil {
		return err
	}
	if err := checkVerdict(verdict, obj, "verdict"); err != nil {
		return err
	}
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	ledger, err := r.LoadLedger()
	if err != nil {
		return err
	}
	var l *Lemma
	for _, x := range ledger.Lemmas {
		if x.ID == id {
			l = x
		}
	}
	if l == nil {
		return fail("unknown lemma %s", id)
	}
	if l.Status != "pending" {
		return fail("lemma %s is already %s", id, l.Status)
	}
	l.Status = "rejected"
	if verdict == "pass" {
		l.Status = "verified"
	}
	l.Objections, l.VerifiedAt = obj, now()
	b, _ := os.ReadFile(l.Path)
	text := strings.Replace(string(b), id+" (pending isolated verification)", id+" ("+l.Status+")", 1)
	if len(obj) > 0 {
		text += "\n## Verifier objections\n\n"
		for _, o := range obj {
			loc := ""
			if o.Location != "" {
				loc = o.Location + ": "
			}
			text += fmt.Sprintf("- [%s] %s%s\n", o.Severity, loc, o.Issue)
		}
	}
	if err := writeAtomic(l.Path, []byte(text)); err != nil {
		return err
	}
	if err := writeJSON(r.P.Ledger(), ledger); err != nil {
		return err
	}
	r.Log("lemma_verdict", map[string]any{"lemma": id, "verdict": verdict})
	return nil
}

// MarkExcluded records a dead end, only on verified evidence.
func (r *Run) MarkExcluded(claim, reason, evidence, directionID string) (*Excluded, error) {
	if err := need(claim, "claim", 8000); err != nil {
		return nil, err
	}
	if err := need(reason, "reason", 8000); err != nil {
		return nil, err
	}
	var e *Excluded
	err := r.mutate(func(st *State) error {
		ledger, err := r.LoadLedger()
		if err != nil {
			return err
		}
		ok := false
		for _, l := range ledger.Lemmas {
			if l.ID == evidence && l.Status == "verified" {
				ok = true
			}
		}
		for _, rd := range st.Rounds {
			if slices.Contains(rd.Accepted, evidence) {
				ok = true
			}
		}
		if !ok {
			return fail("%s is neither a verified ledger lemma nor an accepted candidate; a dead end is recorded only on verified evidence", evidence)
		}
		if directionID != "" {
			d := st.direction(directionID)
			if d == nil {
				return fail("unknown direction %s", directionID)
			}
			d.Status = "excluded"
		}
		e = &Excluded{ID: fmt.Sprintf("X%d", len(ledger.Excluded)+1), Claim: claim, Reason: reason, Evidence: evidence, DirectionID: directionID, At: now()}
		ledger.Excluded = append(ledger.Excluded, e)
		if err := writeJSON(r.P.Ledger(), ledger); err != nil {
			return err
		}
		r.Log("excluded", map[string]any{"id": e.ID, "claim": claim, "evidence": evidence})
		return nil
	})
	return e, err
}

type InstructionArgs struct {
	ForProvers       string   `json:"for_investigators,omitempty"`
	ForVerifiers     string   `json:"for_verifiers,omitempty"`
	AllocationAdvice string   `json:"allocation_advice,omitempty"`
	Observations     []string `json:"observations,omitempty"`
}

// SetInstructions records the process advisor's standing instructions after a round.
func (r *Run) SetInstructions(a InstructionArgs) error {
	return r.mutate(func(st *State) error {
		rd := currentRound(st)
		if rd == nil || rd.Status != "closed" {
			return fail("the process advisor runs after a round closes")
		}
		if !rd.AuditDone {
			return fail("run the auditor for this round first")
		}
		if st.InstructionsVersion >= rd.N {
			return fail("round %d already has the advisor's instructions", rd.N)
		}
		or := func(s, d string) string {
			if strings.TrimSpace(s) == "" {
				return d
			}
			return s
		}
		var obs strings.Builder
		for _, o := range a.Observations {
			obs.WriteString("- " + o + "\n")
		}
		text := fmt.Sprintf("# Standing instructions (after round %d)\n\n_Maintained by the process advisor. No scientific opinions: process only._\n\n## For investigators\n\n%s\n\n## For verifiers\n\n%s\n\n## Allocation advice for the coordinator\n\n%s\n\n## Observed patterns\n\n%s\n",
			rd.N, or(a.ForProvers, "(no change)"), or(a.ForVerifiers, "(no change)"), or(a.AllocationAdvice, "(none)"), or(obs.String(), "(none)"))
		_ = writeAtomic(filepath.Join(r.P.Dir, "instructions", fmt.Sprintf("after-r%d.md", rd.N)), []byte(text))
		if err := writeAtomic(r.P.Instructions(), []byte(text)); err != nil {
			return err
		}
		st.InstructionsVersion = rd.N
		r.Log("instructions", map[string]any{"round": rd.N, "observations": a.Observations})
		return nil
	})
}

// ---------- consolidation ----------

type Candidate struct {
	Round     int    `json:"round"`
	SlotID    string `json:"slot_id"`
	DraftPath string `json:"draft_path"`
}

// BeginConsolidation stops exploring and lists the verified candidates.
func (r *Run) BeginConsolidation() ([]Candidate, error) {
	var out []Candidate
	err := r.mutate(func(st *State) error {
		if err := requirePhase(st, "rounds"); err != nil {
			return err
		}
		if rd := currentRound(st); rd != nil && rd.Status == "open" {
			return fail("round %d is still open", rd.N)
		}
		for _, rd := range st.Rounds {
			for _, id := range rd.Accepted {
				out = append(out, Candidate{Round: rd.N, SlotID: id, DraftPath: r.P.Draft(rd.N, id)})
			}
		}
		if len(out) == 0 {
			return fail("no candidate has cleared verification; there is nothing to consolidate")
		}
		st.Phase = "consolidation"
		r.Log("consolidation", map[string]any{"candidates": len(out)})
		return nil
	})
	return out, err
}

// SelectBest records the comparator's choice.
func (r *Run) SelectBest(slotID, reason string) error {
	if err := need(reason, "reason", 8000); err != nil {
		return err
	}
	return r.mutate(func(st *State) error {
		if err := requirePhase(st, "consolidation"); err != nil {
			return err
		}
		for _, rd := range st.Rounds {
			if slices.Contains(rd.Accepted, slotID) {
				st.Final.Choice = &Choice{SlotID: slotID, Round: rd.N, DraftPath: r.P.Draft(rd.N, slotID), Reason: reason}
				r.Log("select_best", map[string]any{"slot": slotID, "reason": reason})
				return nil
			}
		}
		return fail("%s is not an accepted candidate", slotID)
	})
}

// SubmitManuscript records a version of the self-contained manuscript.
func (r *Run) SubmitManuscript(text string) (int, error) {
	if err := need(text, "manuscript", 0); err != nil {
		return 0, err
	}
	var version int
	err := r.mutate(func(st *State) error {
		if err := requirePhase(st, "consolidation"); err != nil {
			return err
		}
		if st.Final.Choice == nil {
			return fail("the comparator has not chosen a result")
		}
		if m := st.Final.Manuscript; m != nil {
			n := len(st.Final.Audits)
			if n == 0 || st.Final.Audits[n-1].Version != m.Version || st.Final.Audits[n-1].Verdict != "fail" {
				return fail("a manuscript is awaiting its final audit")
			}
			version = m.Version + 1
		} else {
			version = 1
		}
		_ = writeAtomic(filepath.Join(r.P.FinalDir(), fmt.Sprintf("manuscript-v%d.md", version)), []byte(text))
		if err := writeAtomic(r.P.Manuscript(), []byte(text)); err != nil {
			return err
		}
		st.Final.Manuscript = &Manuscript{Version: version, Path: r.P.Manuscript(), At: now()}
		r.Log("manuscript", map[string]any{"version": version})
		return nil
	})
	return version, err
}

// SubmitAudit records the final audit; a pass ends the run.
func (r *Run) SubmitAudit(verdict string, objections []Objection) (string, error) {
	obj, err := normObjections(objections)
	if err != nil {
		return "", err
	}
	if err := checkVerdict(verdict, obj, "audit"); err != nil {
		return "", err
	}
	var phase string
	err = r.mutate(func(st *State) error {
		if err := requirePhase(st, "consolidation"); err != nil {
			return err
		}
		m := st.Final.Manuscript
		if m == nil {
			return fail("there is no manuscript to audit")
		}
		if n := len(st.Final.Audits); n > 0 && st.Final.Audits[n-1].Version == m.Version {
			return fail("manuscript v%d was already audited", m.Version)
		}
		a := Audit{Version: m.Version, Verdict: verdict, Objections: obj, At: now()}
		st.Final.Audits = append(st.Final.Audits, a)
		_ = writeJSON(filepath.Join(r.P.FinalDir(), fmt.Sprintf("audit-v%d.json", m.Version)), a)
		if verdict == "pass" {
			st.Phase = "done"
		}
		phase = st.Phase
		r.Log("audit", map[string]any{"version": m.Version, "verdict": verdict})
		return nil
	})
	return phase, err
}

// Stop ends the run.
func (r *Run) Stop(reason string) error {
	if err := need(reason, "reason", 4000); err != nil {
		return err
	}
	return r.mutate(func(st *State) error {
		if st.Phase == "done" {
			return fail("the run is already done")
		}
		st.Phase, st.StopReason = "stopped", reason
		r.Log("stop", map[string]any{"reason": reason})
		return nil
	})
}

// ---------- reading ----------

type Pooled struct {
	Direction *Direction    `json:"direction"`
	Attempts  []RecordEntry `json:"attempts"`
}

// PooledRecord returns the record grouped by direction.
func (r *Run) PooledRecord(directionID string) ([]Pooled, error) {
	st, err := r.Load()
	if err != nil {
		return nil, err
	}
	all, err := r.Record()
	if err != nil {
		return nil, err
	}
	var out []Pooled
	for _, d := range st.Directions {
		if directionID != "" && d.ID != directionID {
			continue
		}
		p := Pooled{Direction: d, Attempts: []RecordEntry{}}
		for _, e := range all {
			if e.DirectionID == d.ID {
				p.Attempts = append(p.Attempts, e)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Strengths are Bradley–Terry strengths of the directions from the cross verifiers' rankings,
// normalized to sum to 1 (a process fact derived from verdicts, for allocation advice).
func Strengths(st *State) map[string]float64 {
	var ids []string
	for _, d := range st.Directions {
		if d.Status != "excluded" {
			ids = append(ids, d.ID)
		}
	}
	return BradleyTerry(ids, st.Duels)
}

// BradleyTerry fits strengths with the MM algorithm (Hunter 2004), with a small prior of one
// virtual draw against every other item so unseen or undefeated items stay finite.
func BradleyTerry(ids []string, wins map[string]map[string]float64) map[string]float64 {
	n := len(ids)
	out := map[string]float64{}
	if n == 0 {
		return out
	}
	p := make([]float64, n)
	for i := range p {
		p[i] = 1
	}
	w := func(a, b string) float64 { return wins[a][b] + 0.5 }
	for iter := 0; iter < 200; iter++ {
		next := make([]float64, n)
		sum := 0.0
		for i := range ids {
			num, den := 0.0, 0.0
			for j := range ids {
				if i == j {
					continue
				}
				num += w(ids[i], ids[j])
				den += (w(ids[i], ids[j]) + w(ids[j], ids[i])) / (p[i] + p[j])
			}
			next[i] = num / den
			sum += next[i]
		}
		for i := range next {
			next[i] /= sum
		}
		p = next
	}
	for i, id := range ids {
		out[id] = p[i]
	}
	return out
}

// NextStep is the protocol's next step, in words.
func (r *Run) NextStep(st *State) string {
	switch st.Phase {
	case "done":
		return "Done."
	case "stopped":
		return "Stopped."
	case "consolidation":
		if st.Final.Choice == nil {
			return "comparator: select the best verified result"
		}
		m := st.Final.Manuscript
		n := len(st.Final.Audits)
		if m == nil || (n > 0 && st.Final.Audits[n-1].Verdict == "fail" && st.Final.Audits[n-1].Version == m.Version) {
			return "formal writer: manuscript"
		}
		return "final auditor: audit the manuscript"
	}
	rd := currentRound(st)
	if rd == nil {
		return "literature reviewers, then plan round 1"
	}
	if rd.Status == "open" {
		var nb, nd, ns []string
		for _, s := range rd.Slots {
			if s.Abandoned != "" {
				continue
			}
			switch {
			case !s.Briefing:
				nb = append(nb, s.ID)
			case !s.Draft:
				nd = append(nd, s.ID)
			case s.Solo == "":
				ns = append(ns, s.ID)
			}
		}
		switch {
		case len(nb) > 0:
			return "summarizers: briefings for " + strings.Join(nb, ", ")
		case len(nd) > 0:
			return "investigators: candidates for " + strings.Join(nd, ", ")
		case len(ns) > 0:
			return "solo verifiers: " + strings.Join(ns, ", ")
		case !rd.Cross:
			return "cross verifier: one verdict over all candidates of the round"
		}
		return "close the round"
	}
	if !rd.AuditDone {
		return "auditor: propose lemmas"
	}
	if ledger, err := r.LoadLedger(); err == nil {
		for _, l := range ledger.Lemmas {
			if l.Status == "pending" && l.Round == rd.N {
				return "isolated lemma verifiers"
			}
		}
	}
	if st.InstructionsVersion < rd.N {
		return "process advisor: standing instructions"
	}
	return "coordinator: plan the next round or consolidate"
}

// Summary is everything a front end shows about a run.
type Summary struct {
	State     *State             `json:"state"`
	Ledger    *Ledger            `json:"ledger"`
	Record    []RecordEntry      `json:"record"`
	Strengths map[string]float64 `json:"strengths"`
	Next      string             `json:"next"`
	Dir       string             `json:"dir"`
}

func (r *Run) Summary() (*Summary, error) {
	st, err := r.Load()
	if err != nil {
		return nil, err
	}
	l, err := r.LoadLedger()
	if err != nil {
		return nil, err
	}
	rec, _ := r.Record()
	return &Summary{State: st, Ledger: l, Record: nonNil(rec), Strengths: Strengths(st), Next: r.NextStep(st), Dir: r.P.Dir}, nil
}

// ListRuns lists the runs of a workspace, newest first.
func ListRuns(workspace string) []RunInfo {
	dir := filepath.Join(workspace, ".ricercar")
	entries, _ := os.ReadDir(dir)
	var out []RunInfo
	for _, e := range entries {
		d := filepath.Join(dir, e.Name())
		var st State
		if readJSON(filepath.Join(d, "state.json"), &st) != nil {
			continue
		}
		out = append(out, RunInfo{Dir: d, ID: st.RunID, Title: st.Title, Phase: st.Phase, Rounds: len(st.Rounds), Updated: st.Updated, Created: st.Created})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out
}

type RunInfo struct {
	Dir     string `json:"dir"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Phase   string `json:"phase"`
	Rounds  int    `json:"rounds"`
	Updated string `json:"updated"`
	Created string `json:"created"`
}
