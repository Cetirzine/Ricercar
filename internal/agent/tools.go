package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"ricercar/internal/science"
)

// The native kernel's tools, after OpenCode's set (read, write, edit, list, glob, grep, bash,
// webfetch) plus the shared literature tools. Paths: reads anywhere under the read roots, writes
// only under the agent's own directory and the write roots.

type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"input_schema"`
}

type toolbox struct {
	req      Request
	receipts atomic.Int64
}

func newToolbox(req Request) *toolbox { return &toolbox{req: req} }

func (t *toolbox) nextReceipt() int64 { return t.receipts.Add(1) }

func obj(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required}
}
func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func (t *toolbox) specs() []ToolSpec {
	return []ToolSpec{
		{"read_file", "Read a text file (absolute path). Long files: pass offset and limit (lines).", obj(map[string]any{"path": str("absolute path"), "offset": num("first line, 1-based"), "limit": num("number of lines")}, "path")},
		{"write_file", "Create or overwrite a file under your working directory (absolute path).", obj(map[string]any{"path": str("absolute path"), "content": str("full content")}, "path", "content")},
		{"edit_file", "Replace an exact string in a file. old_string must be unique unless replace_all.", obj(map[string]any{"path": str("absolute path"), "old_string": str("exact text"), "new_string": str("replacement"), "replace_all": map[string]any{"type": "boolean"}}, "path", "old_string", "new_string")},
		{"list_dir", "List a directory.", obj(map[string]any{"path": str("absolute path")}, "path")},
		{"glob", "Find files by glob pattern (e.g. **/*.py) under a directory.", obj(map[string]any{"pattern": str("glob"), "path": str("directory (default: working directory)")}, "pattern")},
		{"grep", "Search file contents with a regular expression.", obj(map[string]any{"pattern": str("RE2 regular expression"), "path": str("file or directory"), "include": str("glob of files to search, e.g. *.md")}, "pattern")},
		{"bash", "Run a shell command in your working directory (python, R, julia, etc. as installed). Returns stdout+stderr and the exit code. Default timeout 120 s, max 1800 s.", obj(map[string]any{"command": str("command"), "timeout_s": num("seconds")}, "command")},
		{"web_search", "Search the web (engines chosen for this network: DeepSeek, 博查, Brave, Tavily, SearXNG, Bing, DuckDuckGo). Returns titles, URLs and summaries.", obj(map[string]any{"query": str("search terms; operators like site: work on most engines"), "count": num("results (default 10)")}, "query")},
		{"web_fetch", "Read a web page as text (directly, else through DeepSeek Fetch or Jina Reader when this network cannot reach it).", obj(map[string]any{"url": str("URL")}, "url")},
		{"literature_search", "Search the scholarly literature (OpenAlex, arXiv, Crossref, Europe PMC) with citation counts and retraction flags.", obj(map[string]any{"query": str("search terms"), "sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "openalex, arxiv, crossref, europepmc (default all)"}, "limit": num("results per source (default 12)")}, "query")},
		{"paper_lookup", "Resolve a DOI or arXiv id to its record, to check a citation.", obj(map[string]any{"id": str("DOI or arXiv id")}, "id")},
	}
}

func within(p string, roots []string) bool {
	p = filepath.Clean(p)
	for _, r := range roots {
		if r == "" {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(r), p)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (t *toolbox) readable(p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("use an absolute path")
	}
	if within(p, append(append([]string{t.req.Cwd}, t.req.ReadRoots...), t.req.WriteRoots...)) {
		return nil
	}
	return fmt.Errorf("%s is outside the directories you may read", p)
}

func (t *toolbox) writable(p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("use an absolute path")
	}
	if within(p, append([]string{t.req.Cwd}, t.req.WriteRoots...)) {
		return nil
	}
	return fmt.Errorf("%s is outside the directories you may write (your working directory is %s)", p, t.req.Cwd)
}

func (t *toolbox) run(ctx context.Context, name, args string) (string, bool) {
	var a map[string]any
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return "invalid JSON arguments: " + err.Error(), true
	}
	gs := func(k string) string { v, _ := a[k].(string); return v }
	gi := func(k string) int { v, _ := a[k].(float64); return int(v) }
	out, err := func() (string, error) {
		switch name {
		case "read_file":
			p := gs("path")
			if err := t.readable(p); err != nil {
				return "", err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return "", err
			}
			lines := strings.Split(string(b), "\n")
			off, lim := max(1, gi("offset")), gi("limit")
			if lim <= 0 {
				lim = 2000
			}
			if off > len(lines) {
				return "(past the end of the file)", nil
			}
			end := min(len(lines), off-1+lim)
			var sb strings.Builder
			for i := off - 1; i < end; i++ {
				fmt.Fprintf(&sb, "%6d\t%s\n", i+1, lines[i])
			}
			if end < len(lines) {
				fmt.Fprintf(&sb, "… %d more lines (use offset)\n", len(lines)-end)
			}
			return sb.String(), nil
		case "write_file":
			p := gs("path")
			if err := t.writable(p); err != nil {
				return "", err
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(p, []byte(gs("content")), 0o644); err != nil {
				return "", err
			}
			return fmt.Sprintf("wrote %d bytes to %s", len(gs("content")), p), nil
		case "edit_file":
			p := gs("path")
			if err := t.writable(p); err != nil {
				return "", err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return "", err
			}
			old, nw := gs("old_string"), gs("new_string")
			c := strings.Count(string(b), old)
			all, _ := a["replace_all"].(bool)
			switch {
			case old == "":
				return "", fmt.Errorf("old_string is empty")
			case c == 0:
				return "", fmt.Errorf("old_string not found")
			case c > 1 && !all:
				return "", fmt.Errorf("old_string occurs %d times; make it unique or set replace_all", c)
			}
			res := strings.Replace(string(b), old, nw, map[bool]int{true: -1, false: 1}[all])
			return fmt.Sprintf("replaced %d occurrence(s)", map[bool]int{true: c, false: 1}[all]), os.WriteFile(p, []byte(res), 0o644)
		case "list_dir":
			p := gs("path")
			if err := t.readable(p); err != nil {
				return "", err
			}
			es, err := os.ReadDir(p)
			if err != nil {
				return "", err
			}
			var sb strings.Builder
			for _, e := range es {
				if e.IsDir() {
					sb.WriteString(e.Name() + "/\n")
				} else if info, err := e.Info(); err == nil {
					fmt.Fprintf(&sb, "%s\t%d\n", e.Name(), info.Size())
				}
			}
			return sb.String(), nil
		case "glob":
			root := gs("path")
			if root == "" {
				root = t.req.Cwd
			}
			if err := t.readable(root); err != nil {
				return "", err
			}
			re, err := globRegexp(gs("pattern"))
			if err != nil {
				return "", err
			}
			var hits []string
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				rel, _ := filepath.Rel(root, p)
				if !d.IsDir() && re.MatchString(filepath.ToSlash(rel)) {
					hits = append(hits, p)
				}
				if len(hits) >= 500 {
					return fs.SkipAll
				}
				return nil
			})
			return strings.Join(hits, "\n") + fmt.Sprintf("\n(%d files)", len(hits)), nil
		case "grep":
			root := gs("path")
			if root == "" {
				root = t.req.Cwd
			}
			if err := t.readable(root); err != nil {
				return "", err
			}
			re, err := regexp.Compile(gs("pattern"))
			if err != nil {
				return "", err
			}
			var inc *regexp.Regexp
			if g := gs("include"); g != "" {
				inc, _ = globRegexp(g)
			}
			var sb strings.Builder
			count := 0
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err != nil || count >= 300 {
					return nil
				}
				if d.IsDir() {
					if d.Name() == ".git" || d.Name() == "node_modules" {
						return filepath.SkipDir
					}
					return nil
				}
				if inc != nil && !inc.MatchString(d.Name()) {
					return nil
				}
				f, err := os.Open(p)
				if err != nil {
					return nil
				}
				defer f.Close()
				sc := bufio.NewScanner(f)
				sc.Buffer(make([]byte, 64<<10), 1<<20)
				for ln := 1; sc.Scan(); ln++ {
					if re.MatchString(sc.Text()) {
						fmt.Fprintf(&sb, "%s:%d: %s\n", p, ln, truncate(sc.Text(), 300))
						if count++; count >= 300 {
							break
						}
					}
				}
				return nil
			})
			if count == 0 {
				return "no matches", nil
			}
			return sb.String(), nil
		case "bash":
			to := time.Duration(gi("timeout_s")) * time.Second
			if to <= 0 {
				to = 120 * time.Second
			}
			to = min(to, 1800*time.Second)
			cctx, cancel := context.WithTimeout(ctx, to)
			defer cancel()
			var cmd *exec.Cmd
			if runtime.GOOS == "windows" {
				cmd = exec.CommandContext(cctx, "cmd", "/C", gs("command"))
			} else {
				cmd = exec.CommandContext(cctx, "/bin/sh", "-c", gs("command"))
			}
			cmd.Dir = t.req.Cwd
			cmd.WaitDelay = 3 * time.Second
			b, err := cmd.CombinedOutput()
			code := 0
			if cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			}
			res := string(b) + fmt.Sprintf("\n[exit %d]", code)
			if cctx.Err() == context.DeadlineExceeded {
				res += fmt.Sprintf(" (timed out after %s)", to)
			}
			if err != nil && code == 0 {
				return res, err
			}
			if code != 0 {
				return res, fmt.Errorf("exit %d", code)
			}
			return res, nil
		case "web_search":
			rs, errs := science.WebSearch(ctx, gs("query"), gi("count"))
			return science.FormatWeb(rs, errs), nil
		case "web_fetch":
			return science.Fetch(ctx, gs("url"))
		case "literature_search":
			var srcs []string
			if l, ok := a["sources"].([]any); ok {
				for _, x := range l {
					if s, ok := x.(string); ok {
						srcs = append(srcs, s)
					}
				}
			}
			ps, errs := science.Search(ctx, gs("query"), srcs, gi("limit"))
			return science.Format(ps, errs), nil
		case "paper_lookup":
			p, err := science.Lookup(ctx, gs("id"))
			if err != nil {
				return "", err
			}
			return science.Format([]science.Paper{*p}, nil), nil
		}
		return "", fmt.Errorf("unknown tool %s", name)
	}()
	if err != nil {
		if out != "" {
			return out + "\n" + err.Error(), true
		}
		return "error: " + err.Error(), true
	}
	return out, false
}

func globRegexp(g string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(g); i++ {
		c := g[i]
		switch c {
		case '*':
			if i+1 < len(g) && g[i+1] == '*' {
				b.WriteString(".*")
				i++
				if i+1 < len(g) && g[i+1] == '/' {
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.', '(', ')', '+', '|', '^', '$', '[', ']', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	if !strings.Contains(g, "/") {
		return regexp.Compile("(^|/)" + strings.TrimPrefix(b.String(), "^") + "$")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}
