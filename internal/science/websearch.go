package science

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Web search that works both inside and outside mainland China. Several engines sit behind one
// call; the network's region (probed once, or set by the person) decides their order; two engines
// run at once and their results are merged; a failing engine falls through to the next.
//
//	engine      key                      reachable
//	deepseek    DeepSeek API key         everywhere (server-side search, api.deepseek.com)
//	bocha       博查 API key              mainland China (api.bochaai.com)
//	brave       Brave Search API key     outside China
//	tavily      Tavily API key           outside China
//	searxng     your instance's URL      wherever you host it
//	bing        none (cn.bing.com)       everywhere
//	duckduckgo  none                     outside China
//
// Reading a page goes direct first, then through DeepSeek Fetch (server-side, so pages the local
// network cannot reach still open), then Jina Reader.

// Keys returns the API key for an engine id ("deepseek", "bocha", "brave", "tavily"); set by the app.
var Keys = func(id string) string { return "" }

// SearchPrefs are the person's choices.
type SearchPrefs struct {
	Region  string   `json:"region"`  // auto | cn | global
	SearXNG string   `json:"searxng"` // base URL of a SearXNG instance
	Engines []string `json:"engines"` // preferred order; empty = by region
}

var (
	prefsMu sync.RWMutex
	prefs   = SearchPrefs{Region: "auto"}
)

func SetPrefs(p SearchPrefs) { prefsMu.Lock(); prefs = p; prefsMu.Unlock() }
func Prefs() SearchPrefs     { prefsMu.RLock(); defer prefsMu.RUnlock(); return prefs }

type WebResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	Site    string `json:"site,omitempty"`
	Date    string `json:"date,omitempty"`
	Engine  string `json:"engine"`
}

type engine struct {
	id     string
	usable func() bool
	search func(ctx context.Context, q string, n int) ([]WebResult, error)
}

func hasKey(id string) func() bool { return func() bool { return Keys(id) != "" } }

var engines = map[string]engine{
	"deepseek":   {"deepseek", hasKey("deepseek"), deepseekSearch},
	"bocha":      {"bocha", hasKey("bocha"), bochaSearch},
	"brave":      {"brave", hasKey("brave"), braveSearch},
	"tavily":     {"tavily", hasKey("tavily"), tavilySearch},
	"searxng":    {"searxng", func() bool { return Prefs().SearXNG != "" }, searxngSearch},
	"bing":       {"bing", func() bool { return true }, bingSearch},
	"duckduckgo": {"duckduckgo", func() bool { return true }, ddgSearch},
}

var regionOrder = map[string][]string{
	"cn":     {"deepseek", "bocha", "searxng", "bing", "brave", "tavily", "duckduckgo"},
	"global": {"brave", "tavily", "deepseek", "searxng", "duckduckgo", "bing", "bocha"},
}

var (
	regionMu    sync.Mutex
	regionGuess string
	regionAt    time.Time
)

// Region is "cn" or "global": the person's setting, else a probe of which side of the border
// this network is on (cached for an hour).
func Region(ctx context.Context) string {
	if r := Prefs().Region; r == "cn" || r == "global" {
		return r
	}
	regionMu.Lock()
	defer regionMu.Unlock()
	if regionGuess != "" && time.Since(regionAt) < time.Hour {
		return regionGuess
	}
	reach := func(u string) bool {
		c, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(c, "HEAD", u, nil)
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		resp.Body.Close()
		return true
	}
	var g, b bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); g = reach("https://www.google.com/generate_204") }()
	go func() { defer wg.Done(); b = reach("https://www.baidu.com") }()
	wg.Wait()
	regionGuess = "global"
	if !g && b {
		regionGuess = "cn"
	}
	regionAt = time.Now()
	return regionGuess
}

// Engines returns the usable engines in the order they will be tried.
func Engines(ctx context.Context) []string {
	order := Prefs().Engines
	if len(order) == 0 {
		order = regionOrder[Region(ctx)]
	}
	var out []string
	for _, id := range order {
		if e, ok := engines[id]; ok && e.usable() {
			out = append(out, id)
		}
	}
	return out
}

// WebSearch searches the web. Two engines run at once; if neither answers, the rest are tried in
// turn. Results are merged by URL.
func WebSearch(ctx context.Context, q string, n int) ([]WebResult, []string) {
	if n <= 0 || n > 30 {
		n = 10
	}
	ids := Engines(ctx)
	var errs []string
	var merged []WebResult
	seen := map[string]bool{}
	add := func(rs []WebResult) {
		for _, r := range rs {
			k := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(r.URL, "https://"), "http://"), "/")
			if r.URL == "" || seen[k] {
				continue
			}
			seen[k] = true
			merged = append(merged, r)
		}
	}
	for i := 0; i < len(ids) && len(merged) == 0; {
		batch := ids[i:min(len(ids), i+2)]
		i += len(batch)
		res := make([][]WebResult, len(batch))
		var wg sync.WaitGroup
		var mu sync.Mutex
		for j, id := range batch {
			wg.Add(1)
			go func(j int, id string) {
				defer wg.Done()
				c, cancel := context.WithTimeout(ctx, 14*time.Second)
				defer cancel()
				rs, err := engines[id].search(c, q, n)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, id+": "+truncate(err.Error(), 160))
					return
				}
				for k := range rs {
					rs[k].Engine = id
				}
				res[j] = rs
			}(j, id)
		}
		wg.Wait()
		// Interleave the engines' rankings, so each one's best results come first.
		for k := 0; ; k++ {
			more := false
			for _, rs := range res {
				if k < len(rs) {
					add(rs[k : k+1])
					more = true
				}
			}
			if !more {
				break
			}
		}
	}
	if len(merged) > n*2 {
		merged = merged[:n*2]
	}
	return merged, errs
}

// FormatWeb renders results for a model.
func FormatWeb(rs []WebResult, errs []string) string {
	var b strings.Builder
	for i, r := range rs {
		fmt.Fprintf(&b, "%d. %s\n   %s", i+1, r.Title, r.URL)
		if r.Site != "" || r.Date != "" {
			fmt.Fprintf(&b, "  (%s)", strings.Trim(r.Site+" "+r.Date, " "))
		}
		if r.Snippet != "" {
			b.WriteString("\n   " + truncate(squash(r.Snippet), 600))
		}
		b.WriteString("\n")
	}
	if len(rs) == 0 {
		b.WriteString("No results.\n")
		if len(errs) == 0 {
			b.WriteString("(no search engine is usable: add a DeepSeek, 博查, Brave or Tavily key, or a SearXNG URL, in Settings → Web search)\n")
		}
	}
	for _, e := range errs {
		b.WriteString("(engine unavailable: " + e + ")\n")
	}
	return b.String()
}

// ---------- engines ----------

func postJSON(ctx context.Context, u string, body any, headers map[string]string, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Msg string `json:"msg"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Error.Message + e.Msg
		if msg == "" {
			msg = truncate(string(data), 200)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return json.Unmarshal(data, out)
}

func deepseekSearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	var r struct {
		Results []struct {
			Title, URL, Snippet, Summary string
			SiteName                     *string `json:"site_name"`
			Date                         *string `json:"date"`
		} `json:"results"`
	}
	if len([]rune(q)) > 128 {
		q = string([]rune(q)[:128])
	}
	if err := postJSON(ctx, "https://api.deepseek.com/v1/tools/search", map[string]any{"query": q, "count": min(n, 50)},
		map[string]string{"Authorization": "Bearer " + Keys("deepseek")}, &r); err != nil {
		return nil, err
	}
	var out []WebResult
	for _, x := range r.Results {
		s := x.Summary
		if s == "" {
			s = x.Snippet
		}
		w := WebResult{Title: x.Title, URL: x.URL, Snippet: s}
		if x.SiteName != nil {
			w.Site = *x.SiteName
		}
		if x.Date != nil && len(*x.Date) >= 10 {
			w.Date = (*x.Date)[:10]
		}
		out = append(out, w)
	}
	return out, nil
}

func bochaSearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	var r struct {
		Data struct {
			WebPages struct {
				Value []struct {
					Name, URL, Snippet, Summary, SiteName, DatePublished string
				} `json:"value"`
			} `json:"webPages"`
		} `json:"data"`
	}
	if err := postJSON(ctx, "https://api.bochaai.com/v1/web-search", map[string]any{"query": q, "count": min(n, 50), "summary": true},
		map[string]string{"Authorization": "Bearer " + Keys("bocha")}, &r); err != nil {
		return nil, err
	}
	var out []WebResult
	for _, x := range r.Data.WebPages.Value {
		s := x.Summary
		if s == "" {
			s = x.Snippet
		}
		out = append(out, WebResult{Title: x.Name, URL: x.URL, Snippet: s, Site: x.SiteName, Date: firstN(x.DatePublished, 10)})
	}
	return out, nil
}

func braveSearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.search.brave.com/res/v1/web/search?count="+fmt.Sprint(min(n, 20))+"&q="+url.QueryEscape(q), nil)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", Keys("brave"))
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var r struct {
		Web struct {
			Results []struct {
				Title, URL, Description, Age string
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	var out []WebResult
	for _, x := range r.Web.Results {
		out = append(out, WebResult{Title: stripTags(x.Title), URL: x.URL, Snippet: stripTags(x.Description), Date: x.Age})
	}
	return out, nil
}

func tavilySearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	var r struct {
		Results []struct {
			Title, URL, Content string
		} `json:"results"`
	}
	if err := postJSON(ctx, "https://api.tavily.com/search", map[string]any{"query": q, "max_results": min(n, 20)},
		map[string]string{"Authorization": "Bearer " + Keys("tavily")}, &r); err != nil {
		return nil, err
	}
	var out []WebResult
	for _, x := range r.Results {
		out = append(out, WebResult{Title: x.Title, URL: x.URL, Snippet: x.Content})
	}
	return out, nil
}

func searxngSearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	b, err := get(ctx, strings.TrimRight(Prefs().SearXNG, "/")+"/search?format=json&q="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	var r struct {
		Results []struct {
			Title, URL, Content string
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("the instance did not return JSON (enable format=json in its settings)")
	}
	var out []WebResult
	for i, x := range r.Results {
		if i >= n {
			break
		}
		out = append(out, WebResult{Title: x.Title, URL: x.URL, Snippet: x.Content})
	}
	return out, nil
}

var (
	bingBlock   = regexp.MustCompile(`(?s)<li class="b_algo"[^>]*>(.*?)</li>`)
	bingLink    = regexp.MustCompile(`(?s)<h2[^>]*>\s*<a[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	bingSnippet = regexp.MustCompile(`(?s)<p[^>]*>(.*?)</p>`)
	ddgLink     = regexp.MustCompile(`(?s)<a[^>]*class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	ddgSnippet  = regexp.MustCompile(`(?s)<a[^>]*class="result__snippet"[^>]*>(.*?)</a>`)
)

var cjk = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}]`)

func browserGet(ctx context.Context, u string) (string, error) {
	return browserGetLang(ctx, u, "zh-CN,zh;q=0.9,en;q=0.8")
}

func browserGetLang(ctx context.Context, u, lang string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	req.Header.Set("Accept-Language", lang)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return string(b), nil
}

// bingSearch reads cn.bing.com's result page: the one free engine reachable on both sides.
func bingSearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	// cn.bing.com's own index: its "international" switch (ensearch=1) returns unrelated pages
	// from some networks, so it is not used.
	u, lang := "https://cn.bing.com/search?form=QBLH&count="+fmt.Sprint(min(n, 30))+"&q="+url.QueryEscape(q), "zh-CN,zh;q=0.9,en;q=0.8"
	if !cjk.MatchString(q) {
		lang = "en-US,en;q=0.9,zh-CN;q=0.6"
	}
	page, err := browserGetLang(ctx, u, lang)
	if err != nil {
		return nil, err
	}
	var out []WebResult
	for _, m := range bingBlock.FindAllStringSubmatch(page, -1) {
		l := bingLink.FindStringSubmatch(m[1])
		if l == nil {
			continue
		}
		w := WebResult{URL: bingTarget(html.UnescapeString(l[1])), Title: html.UnescapeString(stripTags(l[2]))}
		if s := bingSnippet.FindStringSubmatch(m[1]); s != nil {
			w.Snippet = html.UnescapeString(stripTags(s[1]))
		}
		if strings.HasPrefix(w.URL, "http") && relevant(q, w) {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no results parsed (the page may have asked for verification)")
	}
	return out, nil
}

// bingTarget unwraps Bing's click-tracking links (…/ck/a?…&u=a1<base64url of the target>).
func bingTarget(u string) string {
	p, err := url.Parse(u)
	if err != nil || !strings.Contains(p.Host, "bing.com") || !strings.HasPrefix(p.Path, "/ck/") {
		return u
	}
	enc := strings.TrimPrefix(p.Query().Get("u"), "a1")
	if b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(enc, "=")); err == nil && strings.HasPrefix(string(b), "http") {
		return string(b)
	}
	return u
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// relevant drops scraped results that share no word with the query (promotions, unrelated
// localized results). Chinese queries are matched by characters.
func relevant(q string, w WebResult) bool {
	text := strings.ToLower(w.Title + " " + w.Snippet)
	n := 0
	for _, t := range wordRe.FindAllString(strings.ToLower(q), -1) {
		if cjk.MatchString(t) {
			for _, r := range t {
				if strings.ContainsRune(text, r) {
					return true
				}
			}
			continue
		}
		if len(t) < 3 {
			continue
		}
		n++
		if strings.Contains(text, t) {
			return true
		}
	}
	return n == 0
}

func ddgSearch(ctx context.Context, q string, n int) ([]WebResult, error) {
	page, err := browserGetLang(ctx, "https://html.duckduckgo.com/html/?q="+url.QueryEscape(q), "en-US,en;q=0.9")
	if err != nil {
		return nil, err
	}
	links := ddgLink.FindAllStringSubmatch(page, -1)
	snips := ddgSnippet.FindAllStringSubmatch(page, -1)
	var out []WebResult
	for i, l := range links {
		u := html.UnescapeString(l[1])
		if p, err := url.Parse(u); err == nil && p.Query().Get("uddg") != "" {
			u = p.Query().Get("uddg")
		}
		w := WebResult{URL: u, Title: html.UnescapeString(stripTags(l[2]))}
		if i < len(snips) {
			w.Snippet = html.UnescapeString(stripTags(snips[i][1]))
		}
		if strings.HasPrefix(w.URL, "http") {
			out = append(out, w)
		}
		if len(out) >= n {
			break
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no results parsed")
	}
	return out, nil
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---------- reading pages ----------

var (
	scriptRe = regexp.MustCompile(`(?is)<(script|style|noscript)[^>]*>.*?</(script|style|noscript)>`)
	blockRe  = regexp.MustCompile(`(?i)<(br|p|div|li|h[1-6]|tr)[^>]*>`)
	blanksRe = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// HTMLText reduces a page to its readable text.
func HTMLText(h string) string {
	h = scriptRe.ReplaceAllString(h, "")
	h = blockRe.ReplaceAllString(h, "\n")
	h = tagRe.ReplaceAllString(h, "")
	return strings.TrimSpace(blanksRe.ReplaceAllString(html.UnescapeString(h), "\n\n"))
}

// Fetch reads a page: directly, then through DeepSeek Fetch (server-side: reaches pages this
// network cannot), then through Jina Reader. It says which way it came.
func Fetch(ctx context.Context, u string) (string, error) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", errors.New("only http and https URLs")
	}
	var errs []string
	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	req, _ := http.NewRequestWithContext(c, "GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	resp, err := client.Do(req)
	if err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		ct := resp.Header.Get("Content-Type")
		if resp.StatusCode < 300 && len(b) > 0 {
			cancel()
			body := string(b)
			if strings.Contains(ct, "html") {
				body = HTMLText(body)
			}
			if len(strings.TrimSpace(body)) > 200 || !strings.Contains(ct, "html") {
				return fmt.Sprintf("HTTP %d %s (direct)\n\n%s", resp.StatusCode, ct, truncate(body, 40000)), nil
			}
			errs = append(errs, "direct: page had almost no text (likely rendered by script)")
		} else {
			errs = append(errs, fmt.Sprintf("direct: HTTP %d", resp.StatusCode))
		}
	} else {
		errs = append(errs, "direct: "+truncate(err.Error(), 120))
	}
	cancel()
	if Keys("deepseek") != "" {
		var r struct{ Title, Content string }
		c, cancel := context.WithTimeout(ctx, 40*time.Second)
		err := postJSON(c, "https://api.deepseek.com/v1/tools/fetch", map[string]any{"url": u}, map[string]string{"Authorization": "Bearer " + Keys("deepseek")}, &r)
		cancel()
		if err == nil && r.Content != "" {
			return fmt.Sprintf("%s (via DeepSeek Fetch)\n\n%s", r.Title, truncate(r.Content, 40000)), nil
		}
		if err != nil {
			errs = append(errs, "deepseek: "+truncate(err.Error(), 120))
		}
	}
	c2, cancel2 := context.WithTimeout(ctx, 30*time.Second)
	defer cancel2()
	if b, err := browserGet(c2, "https://r.jina.ai/"+u); err == nil && strings.TrimSpace(b) != "" {
		return "(via Jina Reader)\n\n" + truncate(b, 40000), nil
	} else if err != nil {
		errs = append(errs, "jina: "+truncate(err.Error(), 120))
	}
	return "", errors.New("could not read the page: " + strings.Join(errs, "; "))
}

// ---------- DeepSeek as a research helper ----------

// Research asks deepseek-flash, with DeepSeek's server-side web search and URL reading, to
// research a question and answer with cited sources. It lets a model that cannot call tools work
// from evidence anyway.
func Research(ctx context.Context, question string) (string, error) {
	key := Keys("deepseek")
	if key == "" {
		return "", errors.New("no DeepSeek API key")
	}
	body := map[string]any{
		"model":    "deepseek-flash",
		"thinking": map[string]string{"type": "enabled"},
		"tools":    []map[string]string{{"type": "deepseek_web_search"}, {"type": "deepseek_read_url"}},
		"messages": []map[string]string{
			{"role": "system", "content": "You research for another scientist. Search and read primary sources, then report what they say with exact figures, statements and identifiers. Do not solve the task itself; do not speculate. Cite every claim."},
			{"role": "user", "content": question},
		},
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content     string `json:"content"`
				Annotations []struct {
					URLCitation struct {
						URL   string `json:"url"`
						Title string `json:"title"`
					} `json:"url_citation"`
				} `json:"annotations"`
			} `json:"message"`
		} `json:"choices"`
	}
	c, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	if err := postJSON(c, "https://api.deepseek.com/chat/completions", body, map[string]string{"Authorization": "Bearer " + key}, &r); err != nil {
		return "", err
	}
	if len(r.Choices) == 0 {
		return "", errors.New("DeepSeek returned no answer")
	}
	m := r.Choices[0].Message
	var b strings.Builder
	b.WriteString(m.Content)
	seen := map[string]bool{}
	for _, a := range m.Annotations {
		if u := a.URLCitation.URL; u != "" && !seen[u] {
			if len(seen) == 0 {
				b.WriteString("\n\nSources:\n")
			}
			seen[u] = true
			fmt.Fprintf(&b, "- %s — %s\n", a.URLCitation.Title, u)
		}
	}
	return b.String(), nil
}
