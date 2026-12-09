package websearch

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var (
	reTags     = regexp.MustCompile(`(?s)<[^>]+>`)
	reScript   = regexp.MustCompile(`(?is)<(script|style|noscript|svg|head)[^>]*>.*?</(script|style|noscript|svg|head)>`)
	reBreaks   = regexp.MustCompile(`(?i)</?(p|div|br|li|tr|h[1-6]|section|article|pre)[^>]*>`)
	reSpaces   = regexp.MustCompile(`[ \t\f\r]+`)
	reBlank    = regexp.MustCompile(`\n{3,}`)
	reDDGLink  = regexp.MustCompile(`(?s)<a[^>]+class="result__a"[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnip  = regexp.MustCompile(`(?s)<a[^>]+class="result__snippet"[^>]*>(.*?)</a>`)
	reDDGSnip2 = regexp.MustCompile(`(?s)<div[^>]+class="result__snippet"[^>]*>(.*?)</div>`)
)

func stripTags(s string) string {
	return strings.TrimSpace(html.UnescapeString(reTags.ReplaceAllString(s, "")))
}

// HTMLToText turns a page into readable plain text: scripts/styles dropped,
// block elements become line breaks, entities decoded, whitespace collapsed.
func HTMLToText(page string) string {
	page = reScript.ReplaceAllString(page, " ")
	page = reBreaks.ReplaceAllString(page, "\n")
	page = reTags.ReplaceAllString(page, "")
	page = html.UnescapeString(page)
	lines := strings.Split(page, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(reSpaces.ReplaceAllString(l, " "))
	}
	return strings.TrimSpace(reBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// ddg scrapes DuckDuckGo's no-JavaScript HTML endpoint. It needs no key, but
// it is a best-effort scrape: if the markup changes it returns no results
// instead of failing loudly, so prefer a keyed backend for anything important.
type ddg struct {
	hc   *http.Client
	base string
}

func (d *ddg) Name() string { return "duckduckgo" }
func (d *ddg) Search(ctx context.Context, q string, n int) ([]Result, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", d.base, strings.NewReader(url.Values{"q": {q}}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; gif-agent)")
	resp, err := d.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	return parseDDG(string(data), n), nil
}

func parseDDG(page string, n int) []Result {
	links := reDDGLink.FindAllStringSubmatch(page, -1)
	snips := reDDGSnip.FindAllStringSubmatch(page, -1)
	if len(snips) == 0 {
		snips = reDDGSnip2.FindAllStringSubmatch(page, -1)
	}
	var out []Result
	for i, l := range links {
		if len(out) >= n {
			break
		}
		u := ddgTarget(html.UnescapeString(l[1]))
		if u == "" {
			continue
		}
		r := Result{Title: stripTags(l[2]), URL: u}
		if i < len(snips) {
			r.Snippet = stripTags(snips[i][1])
		}
		out = append(out, r)
	}
	return out
}

// ddgTarget unwraps DuckDuckGo's redirect links (//duckduckgo.com/l/?uddg=…)
// and drops ads and non-http targets.
func ddgTarget(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if strings.HasSuffix(u.Host, "duckduckgo.com") {
		if strings.Contains(u.Path, "y.js") { // sponsored result
			return ""
		}
		t := u.Query().Get("uddg")
		if t == "" {
			return ""
		}
		href = t
		if u, err = url.Parse(href); err != nil {
			return ""
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return href
}
