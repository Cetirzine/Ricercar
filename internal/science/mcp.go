package science

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"sync"
)

// ServeMCP runs a minimal MCP stdio server (protocol 2025-06-18) exposing the literature tools to
// CLI agents: `ricercar mcp`. Claude Code reaches it as mcp__ricercar__*, Codex as ricercar.*.
func ServeMCP(in io.Reader, out io.Writer) error {
	var mu sync.Mutex
	enc := json.NewEncoder(out)
	send := func(v any) { mu.Lock(); _ = enc.Encode(v); mu.Unlock() }
	tools := []map[string]any{
		{"name": "literature_search", "description": "Search the scholarly literature (OpenAlex, arXiv, Crossref, Europe PMC) with citation counts and retraction flags.",
			"inputSchema": map[string]any{"type": "object", "required": []string{"query"}, "properties": map[string]any{
				"query":   map[string]any{"type": "string"},
				"sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "openalex, arxiv, crossref, europepmc (default all)"},
				"limit":   map[string]any{"type": "integer"}}}},
		{"name": "paper_lookup", "description": "Resolve a DOI or arXiv id to its record, to check a citation (title, authors, venue, retraction).",
			"inputSchema": map[string]any{"type": "object", "required": []string{"id"}, "properties": map[string]any{"id": map[string]any{"type": "string"}}}},
		{"name": "web_search", "description": "Search the web with engines that work on this network (inside or outside mainland China): DeepSeek, 博查, Brave, Tavily, SearXNG, Bing, DuckDuckGo.",
			"inputSchema": map[string]any{"type": "object", "required": []string{"query"}, "properties": map[string]any{"query": map[string]any{"type": "string"}, "count": map[string]any{"type": "integer"}}}},
		{"name": "web_fetch", "description": "Read a web page as text; falls back to DeepSeek Fetch or Jina Reader when this network cannot reach the page.",
			"inputSchema": map[string]any{"type": "object", "required": []string{"url"}, "properties": map[string]any{"url": map[string]any{"type": "string"}}}},
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	var wg sync.WaitGroup
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.ID == nil {
			continue // notifications need no answer
		}
		reply := func(result any) { send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{"name": "ricercar", "version": "0.1.0"}})
		case "ping":
			reply(map[string]any{})
		case "tools/list":
			reply(map[string]any{"tools": tools})
		case "tools/call":
			wg.Add(1)
			go func(id json.RawMessage, params json.RawMessage) {
				defer wg.Done()
				var p struct {
					Name string `json:"name"`
					Args struct {
						Query   string   `json:"query"`
						Sources []string `json:"sources"`
						Limit   int      `json:"limit"`
						ID      string   `json:"id"`
						Count   int      `json:"count"`
						URL     string   `json:"url"`
					} `json:"arguments"`
				}
				_ = json.Unmarshal(params, &p)
				text, isErr := "", false
				switch p.Name {
				case "literature_search":
					ps, errs := Search(context.Background(), p.Args.Query, p.Args.Sources, p.Args.Limit)
					text = Format(ps, errs)
				case "paper_lookup":
					paper, err := Lookup(context.Background(), p.Args.ID)
					if err != nil {
						text, isErr = err.Error(), true
					} else {
						text = Format([]Paper{*paper}, nil)
					}
				case "web_search":
					rs, errs := WebSearch(context.Background(), p.Args.Query, p.Args.Count)
					text = FormatWeb(rs, errs)
				case "web_fetch":
					out, err := Fetch(context.Background(), p.Args.URL)
					if err != nil {
						text, isErr = err.Error(), true
					} else {
						text = out
					}
				default:
					text, isErr = "unknown tool "+p.Name, true
				}
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}})
			}(m.ID, m.Params)
		default:
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "unknown method " + m.Method}})
		}
	}
	wg.Wait()
	return sc.Err()
}
