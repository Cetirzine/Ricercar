package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

// Server exposes the service to a browser: POST /api/<Method> with a JSON array of arguments,
// GET /api/events for server-sent events, and the built front end. Every request carries the
// session token (header X-Ricercar-Token or ?t=), so other local pages and users cannot drive it.
type Server struct {
	svc   *Ricercar
	token string
	web   string
	mu    sync.Mutex
	subs  map[chan []byte]struct{}
}

// NewServer serves the service; dataDir "" means the user's configuration folder.
func NewServer(web, dataDir string) (*Server, *Ricercar) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s := &Server{token: hex.EncodeToString(b), web: web, subs: map[chan []byte]struct{}{}}
	if dataDir == "" {
		d, _ := os.UserConfigDir()
		dataDir = filepath.Join(d, "Ricercar")
	}
	_ = os.MkdirAll(dataDir, 0o755)
	s.svc = New(Options{DataDir: dataDir, Keys: &FileKeys{Path: filepath.Join(dataDir, "keys.json")}, Web: true,
		Emit: func(kind string, payload any) { s.broadcast(Event{Kind: kind, Data: payload}) }})
	return s, s.svc
}

func (s *Server) Token() string { return s.token }

func (s *Server) broadcast(e Event) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- b:
		default: // a slow page drops events rather than blocking the swarm; it reloads snapshots
		}
	}
}

func (s *Server) authorized(r *http.Request) bool {
	t := r.Header.Get("X-Ricercar-Token")
	if t == "" {
		t = r.URL.Query().Get("t")
	}
	return t == s.token
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/events":
		if !s.authorized(r) {
			http.Error(w, "unauthorized", 401)
			return
		}
		s.events(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/"):
		if !s.authorized(r) {
			http.Error(w, "unauthorized", 401)
			return
		}
		s.call(w, r, strings.TrimPrefix(r.URL.Path, "/api/"))
	default:
		p := filepath.Join(s.web, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			p = filepath.Join(s.web, "index.html")
		}
		http.ServeFile(w, r, p)
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch := make(chan []byte, 512)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.subs, ch); s.mu.Unlock() }()
	fmt.Fprint(w, ": connected\n\n")
	fl.Flush()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

var ctxType = reflect.TypeOf((*context.Context)(nil)).Elem()
var errType = reflect.TypeOf((*error)(nil)).Elem()

// call invokes a method of the service by name, decoding the JSON arguments into its parameters.
func (s *Server) call(w http.ResponseWriter, r *http.Request, name string) {
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, msg string) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	if r.Method != http.MethodPost {
		fail(405, "POST only")
		return
	}
	m := reflect.ValueOf(s.svc).MethodByName(name)
	if !m.IsValid() || name == "PickWorkspace" {
		fail(404, "unknown method "+name)
		return
	}
	var raw []json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil && err.Error() != "EOF" {
		fail(400, "arguments must be a JSON array")
		return
	}
	t := m.Type()
	var in []reflect.Value
	ai := 0
	for i := 0; i < t.NumIn(); i++ {
		pt := t.In(i)
		if pt == ctxType {
			in = append(in, reflect.ValueOf(r.Context()))
			continue
		}
		v := reflect.New(pt)
		if ai < len(raw) {
			if err := json.Unmarshal(raw[ai], v.Interface()); err != nil {
				fail(400, fmt.Sprintf("argument %d: %v", ai+1, err))
				return
			}
		}
		ai++
		in = append(in, v.Elem())
	}
	out := m.Call(in)
	var result any
	for _, o := range out {
		if o.Type().Implements(errType) {
			if !o.IsNil() {
				fail(400, o.Interface().(error).Error())
				return
			}
			continue
		}
		result = o.Interface()
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
}
