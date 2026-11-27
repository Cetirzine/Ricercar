// Package science holds the research tools agents share: literature search over open
// scholarly indexes (after SieveSci: OpenAlex, arXiv, Crossref, Europe PMC, with citation counts
// and de-duplication by DOI), and paper lookup. Every source is open and needs no key.
package science

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var client = &http.Client{Timeout: 25 * time.Second}

const userAgent = "Ricercar/0.1 (research harness)"

type Paper struct {
	Title     string   `json:"title"`
	Authors   []string `json:"authors,omitempty"`
	Year      int      `json:"year,omitempty"`
	Venue     string   `json:"venue,omitempty"`
	DOI       string   `json:"doi,omitempty"`
	ArXiv     string   `json:"arxiv,omitempty"`
	URL       string   `json:"url,omitempty"`
	Abstract  string   `json:"abstract,omitempty"`
	Citations int      `json:"citations,omitempty"`
	Source    string   `json:"source"`
	Retracted bool     `json:"retracted,omitempty"`
}

func get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return b, err
}

// Search queries the sources in parallel ("" or "all" for every source) and merges the results:
// duplicates (same DOI or arXiv id or title) are joined, then sorted by citations.
func Search(ctx context.Context, query string, sources []string, limit int) ([]Paper, []string) {
	if limit <= 0 || limit > 50 {
		limit = 12
	}
	all := map[string]func(context.Context, string, int) ([]Paper, error){
		"openalex": openAlex, "arxiv": arxiv, "crossref": crossref, "europepmc": europePMC,
	}
	if len(sources) == 0 || (len(sources) == 1 && sources[0] == "all") {
		sources = []string{"openalex", "arxiv", "crossref", "europepmc"}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var out []Paper
	var errs []string
	for _, src := range sources {
		fn := all[strings.ToLower(src)]
		if fn == nil {
			errs = append(errs, "unknown source "+src)
			continue
		}
		wg.Add(1)
		go func(name string, fn func(context.Context, string, int) ([]Paper, error)) {
			defer wg.Done()
			ps, err := fn(ctx, query, limit)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, name+": "+err.Error())
				return
			}
			out = append(out, ps...)
		}(src, fn)
	}
	wg.Wait()
	merged := dedupe(out)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Citations > merged[j].Citations })
	if len(merged) > limit*2 {
		merged = merged[:limit*2]
	}
	return merged, errs
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

func key(p Paper) string {
	if p.DOI != "" {
		return "doi:" + strings.ToLower(p.DOI)
	}
	if p.ArXiv != "" {
		return "arxiv:" + strings.Split(p.ArXiv, "v")[0]
	}
	return "t:" + nonWord.ReplaceAllString(strings.ToLower(p.Title), "")
}

func dedupe(ps []Paper) []Paper {
	idx := map[string]int{}
	tidx := map[string]int{}
	var out []Paper
	for _, p := range ps {
		if strings.TrimSpace(p.Title) == "" {
			continue
		}
		k, t := key(p), "t:"+nonWord.ReplaceAllString(strings.ToLower(p.Title), "")
		i, ok := idx[k]
		if !ok {
			i, ok = tidx[t]
		}
		if ok {
			q := &out[i]
			q.Citations = max(q.Citations, p.Citations)
			if q.DOI == "" {
				q.DOI = p.DOI
			}
			if q.ArXiv == "" {
				q.ArXiv = p.ArXiv
			}
			if q.Abstract == "" {
				q.Abstract = p.Abstract
			}
			q.Retracted = q.Retracted || p.Retracted
			if !strings.Contains(q.Source, p.Source) {
				q.Source += "+" + p.Source
			}
			continue
		}
		idx[k], tidx[t] = len(out), len(out)
		out = append(out, p)
	}
	return out
}

func openAlex(ctx context.Context, q string, limit int) ([]Paper, error) {
	b, err := get(ctx, "https://api.openalex.org/works?per-page="+fmt.Sprint(limit)+"&search="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	var r struct {
		Results []struct {
			Title       string           `json:"title"`
			Year        int              `json:"publication_year"`
			DOI         string           `json:"doi"`
			Cited       int              `json:"cited_by_count"`
			IsRetracted bool             `json:"is_retracted"`
			Inverted    map[string][]int `json:"abstract_inverted_index"`
			Authorships []struct {
				Author struct {
					Name string `json:"display_name"`
				} `json:"author"`
			} `json:"authorships"`
			Location struct {
				Source *struct {
					Name string `json:"display_name"`
				} `json:"source"`
				URL string `json:"landing_page_url"`
			} `json:"primary_location"`
			IDs struct {
				OpenAlex string `json:"openalex"`
			} `json:"ids"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Paper
	for _, w := range r.Results {
		p := Paper{Title: w.Title, Year: w.Year, DOI: strings.TrimPrefix(w.DOI, "https://doi.org/"), Citations: w.Cited, Source: "openalex", Retracted: w.IsRetracted, URL: w.Location.URL}
		if w.Location.Source != nil {
			p.Venue = w.Location.Source.Name
		}
		for i, a := range w.Authorships {
			if i == 6 {
				p.Authors = append(p.Authors, "et al.")
				break
			}
			p.Authors = append(p.Authors, a.Author.Name)
		}
		p.Abstract = truncate(uninvert(w.Inverted), 1200)
		if p.URL == "" {
			p.URL = w.IDs.OpenAlex
		}
		out = append(out, p)
	}
	return out, nil
}

func uninvert(inv map[string][]int) string {
	if len(inv) == 0 {
		return ""
	}
	pos := map[int]string{}
	maxp := 0
	for w, ps := range inv {
		for _, p := range ps {
			pos[p] = w
			maxp = max(maxp, p)
		}
	}
	words := make([]string, 0, maxp+1)
	for i := 0; i <= maxp; i++ {
		if w, ok := pos[i]; ok {
			words = append(words, w)
		}
	}
	return strings.Join(words, " ")
}

func arxiv(ctx context.Context, q string, limit int) ([]Paper, error) {
	return arxivQuery(ctx, "https://export.arxiv.org/api/query?max_results="+fmt.Sprint(limit)+"&search_query=all:"+url.QueryEscape(q))
}

func arxivQuery(ctx context.Context, u string) ([]Paper, error) {
	b, err := get(ctx, u)
	if err != nil {
		return nil, err
	}
	var feed struct {
		Entries []struct {
			ID        string `xml:"id"`
			Title     string `xml:"title"`
			Summary   string `xml:"summary"`
			Published string `xml:"published"`
			Authors   []struct {
				Name string `xml:"name"`
			} `xml:"author"`
			DOI string `xml:"doi"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return nil, err
	}
	var out []Paper
	for _, e := range feed.Entries {
		id := e.ID[strings.LastIndex(e.ID, "/abs/")+5:]
		p := Paper{Title: squash(e.Title), Abstract: truncate(squash(e.Summary), 1200), ArXiv: id, URL: "https://arxiv.org/abs/" + id, Source: "arxiv", DOI: e.DOI, Venue: "arXiv"}
		if len(e.Published) >= 4 {
			fmt.Sscan(e.Published[:4], &p.Year)
		}
		for i, a := range e.Authors {
			if i == 6 {
				p.Authors = append(p.Authors, "et al.")
				break
			}
			p.Authors = append(p.Authors, a.Name)
		}
		out = append(out, p)
	}
	return out, nil
}

func crossref(ctx context.Context, q string, limit int) ([]Paper, error) {
	b, err := get(ctx, "https://api.crossref.org/works?rows="+fmt.Sprint(limit)+"&query="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	var r struct {
		Message struct {
			Items []struct {
				Title     []string `json:"title"`
				DOI       string   `json:"DOI"`
				URL       string   `json:"URL"`
				Container []string `json:"container-title"`
				Cited     int      `json:"is-referenced-by-count"`
				Issued    struct {
					Parts [][]int `json:"date-parts"`
				} `json:"issued"`
				Author []struct {
					Given  string `json:"given"`
					Family string `json:"family"`
				} `json:"author"`
				Abstract string `json:"abstract"`
				Update   []struct {
					Type string `json:"type"`
				} `json:"update-to"`
			} `json:"items"`
		} `json:"message"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Paper
	for _, it := range r.Message.Items {
		if len(it.Title) == 0 {
			continue
		}
		p := Paper{Title: it.Title[0], DOI: it.DOI, URL: it.URL, Citations: it.Cited, Source: "crossref", Abstract: truncate(stripTags(it.Abstract), 1200)}
		if len(it.Container) > 0 {
			p.Venue = it.Container[0]
		}
		if len(it.Issued.Parts) > 0 && len(it.Issued.Parts[0]) > 0 {
			p.Year = it.Issued.Parts[0][0]
		}
		for i, a := range it.Author {
			if i == 6 {
				p.Authors = append(p.Authors, "et al.")
				break
			}
			p.Authors = append(p.Authors, strings.TrimSpace(a.Given+" "+a.Family))
		}
		for _, u := range it.Update {
			if u.Type == "retraction" {
				p.Retracted = true
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func europePMC(ctx context.Context, q string, limit int) ([]Paper, error) {
	b, err := get(ctx, "https://www.ebi.ac.uk/europepmc/webservices/rest/search?format=json&resultType=core&pageSize="+fmt.Sprint(limit)+"&query="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	var r struct {
		ResultList struct {
			Result []struct {
				Title    string `json:"title"`
				Authors  string `json:"authorString"`
				Year     string `json:"pubYear"`
				Journal  string `json:"journalTitle"`
				DOI      string `json:"doi"`
				PMID     string `json:"pmid"`
				Cited    int    `json:"citedByCount"`
				Abstract string `json:"abstractText"`
				PubType  struct {
					Types []string `json:"pubType"`
				} `json:"pubTypeList"`
			} `json:"result"`
		} `json:"resultList"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Paper
	for _, it := range r.ResultList.Result {
		p := Paper{Title: strings.TrimSuffix(it.Title, "."), Venue: it.Journal, DOI: it.DOI, Citations: it.Cited, Source: "europepmc", Abstract: truncate(stripTags(it.Abstract), 1200)}
		fmt.Sscan(it.Year, &p.Year)
		if it.Authors != "" {
			p.Authors = strings.Split(truncate(it.Authors, 200), ", ")
		}
		if it.PMID != "" {
			p.URL = "https://europepmc.org/article/MED/" + it.PMID
		}
		for _, t := range it.PubType.Types {
			if strings.Contains(strings.ToLower(t), "retract") {
				p.Retracted = true
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Lookup resolves a DOI or an arXiv id to its record (Crossref / arXiv), to check a citation.
func Lookup(ctx context.Context, id string) (*Paper, error) {
	id = strings.TrimSpace(id)
	id = strings.TrimPrefix(strings.TrimPrefix(id, "https://doi.org/"), "doi:")
	if strings.HasPrefix(id, "10.") {
		b, err := get(ctx, "https://api.crossref.org/works/"+url.PathEscape(id))
		if err != nil {
			return nil, err
		}
		var r struct {
			Message json.RawMessage `json:"message"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		ps, err := parseCrossrefItems([]byte(`{"message":{"items":[` + string(r.Message) + `]}}`))
		if err != nil || len(ps) == 0 {
			return nil, fmt.Errorf("no Crossref record for %s", id)
		}
		return &ps[0], nil
	}
	id = strings.TrimPrefix(strings.TrimPrefix(id, "arXiv:"), "https://arxiv.org/abs/")
	ps, err := arxivByID(ctx, id)
	if err != nil || len(ps) == 0 {
		return nil, fmt.Errorf("no arXiv record for %s", id)
	}
	return &ps[0], nil
}

func arxivByID(ctx context.Context, id string) ([]Paper, error) {
	return arxivQuery(ctx, "https://export.arxiv.org/api/query?id_list="+url.QueryEscape(id))
}

func parseCrossrefItems(b []byte) ([]Paper, error) {
	var r struct {
		Message struct {
			Items []json.RawMessage `json:"items"`
		} `json:"message"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Paper
	for _, raw := range r.Message.Items {
		var it struct {
			Title     []string `json:"title"`
			DOI       string   `json:"DOI"`
			URL       string   `json:"URL"`
			Container []string `json:"container-title"`
			Cited     int      `json:"is-referenced-by-count"`
			Issued    struct {
				Parts [][]int `json:"date-parts"`
			} `json:"issued"`
			Author []struct {
				Given  string `json:"given"`
				Family string `json:"family"`
			} `json:"author"`
		}
		if json.Unmarshal(raw, &it) != nil || len(it.Title) == 0 {
			continue
		}
		p := Paper{Title: it.Title[0], DOI: it.DOI, URL: it.URL, Citations: it.Cited, Source: "crossref"}
		if len(it.Container) > 0 {
			p.Venue = it.Container[0]
		}
		if len(it.Issued.Parts) > 0 && len(it.Issued.Parts[0]) > 0 {
			p.Year = it.Issued.Parts[0][0]
		}
		for _, a := range it.Author {
			p.Authors = append(p.Authors, strings.TrimSpace(a.Given+" "+a.Family))
		}
		out = append(out, p)
	}
	return out, nil
}

var tagRe = regexp.MustCompile(`<[^>]+>`)
var wsRe = regexp.MustCompile(`\s+`)

func stripTags(s string) string { return squash(tagRe.ReplaceAllString(s, " ")) }
func squash(s string) string    { return strings.TrimSpace(wsRe.ReplaceAllString(s, " ")) }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Format renders papers as compact Markdown for a model.
func Format(ps []Paper, errs []string) string {
	var b strings.Builder
	for i, p := range ps {
		fmt.Fprintf(&b, "%d. **%s**", i+1, p.Title)
		if p.Year > 0 {
			fmt.Fprintf(&b, " (%d)", p.Year)
		}
		b.WriteString("\n   ")
		if len(p.Authors) > 0 {
			b.WriteString(strings.Join(p.Authors, ", ") + " · ")
		}
		if p.Venue != "" {
			b.WriteString(p.Venue + " · ")
		}
		if p.DOI != "" {
			b.WriteString("doi:" + p.DOI + " · ")
		}
		if p.ArXiv != "" {
			b.WriteString("arXiv:" + p.ArXiv + " · ")
		}
		fmt.Fprintf(&b, "cited %d · %s", p.Citations, p.Source)
		if p.Retracted {
			b.WriteString(" · **RETRACTED**")
		}
		if p.URL != "" {
			b.WriteString("\n   " + p.URL)
		}
		if p.Abstract != "" {
			b.WriteString("\n   " + truncate(p.Abstract, 500))
		}
		b.WriteString("\n")
	}
	if len(ps) == 0 {
		b.WriteString("No results.\n")
	}
	for _, e := range errs {
		b.WriteString("(source unavailable: " + e + ")\n")
	}
	return b.String()
}
