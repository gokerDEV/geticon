package geticon

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Candidate describes a discovered website icon URL and its metadata.
type Candidate struct {
	URL    string `json:"url"`
	Rel    string `json:"rel"`
	Type   string `json:"type,omitempty"`
	Sizes  string `json:"sizes,omitempty"`
	Width  int    `json:"width,omitempty"`
	Source string `json:"source"` // "html", "manifest", or "fallback"
	Score  int    `json:"score"`
}

var (
	linkTagRe = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRe    = regexp.MustCompile(`(?i)([a-z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	sizeRe    = regexp.MustCompile(`(?i)(\d+)\s*x\s*(\d+)`)
)

// ParseHTMLIcons extracts and ranks all icon candidates from an HTML document,
// plus an optional Web App Manifest URL if <link rel="manifest"> is present.
func ParseHTMLIcons(base *url.URL, html string) (candidates []Candidate, manifestURL string) {
	seen := make(map[string]struct{})
	matches := linkTagRe.FindAllString(html, -1)

	for _, tag := range matches {
		attrs := parseAttrs(tag)
		rel := strings.ToLower(strings.TrimSpace(attrs["rel"]))
		href := strings.TrimSpace(attrs["href"])
		if rel == "" || href == "" {
			continue
		}

		resolved := resolveHref(base, href)
		if resolved == "" {
			continue
		}

		if rel == "manifest" && manifestURL == "" {
			manifestURL = resolved
			continue
		}

		if !isIconRel(rel) {
			continue
		}
		if _, dup := seen[resolved]; dup {
			continue
		}
		seen[resolved] = struct{}{}

		typ := strings.ToLower(strings.TrimSpace(attrs["type"]))
		sizes := strings.TrimSpace(attrs["sizes"])
		width := parseMaxWidth(sizes)
		candidates = append(candidates, Candidate{
			URL:    resolved,
			Rel:    rel,
			Type:   typ,
			Sizes:  sizes,
			Width:  width,
			Source: "html",
			Score:  scoreCandidate(rel, typ, resolved, width),
		})
	}

	SortCandidates(candidates)
	return candidates, manifestURL
}

// ParseManifestIcons extracts icons from a Web App Manifest JSON document.
func ParseManifestIcons(manifestBase *url.URL, rawJSON []byte) []Candidate {
	var manifest struct {
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rawJSON, &manifest); err != nil {
		return nil
	}

	var out []Candidate
	for _, ic := range manifest.Icons {
		resolved := resolveHref(manifestBase, ic.Src)
		if resolved == "" {
			continue
		}
		w := parseMaxWidth(ic.Sizes)
		typ := strings.ToLower(strings.TrimSpace(ic.Type))
		out = append(out, Candidate{
			URL:    resolved,
			Rel:    "manifest",
			Type:   typ,
			Sizes:  ic.Sizes,
			Width:  w,
			Source: "manifest",
			Score:  scoreCandidate("manifest", typ, resolved, w),
		})
	}
	SortCandidates(out)
	return out
}

// SortCandidates orders icon candidates from highest quality/resolution to lowest.
func SortCandidates(list []Candidate) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Score != list[j].Score {
			return list[i].Score > list[j].Score
		}
		return list[i].Width > list[j].Width
	})
}

func parseAttrs(tag string) map[string]string {
	attrs := make(map[string]string)
	for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
		key := strings.ToLower(m[1])
		val := m[2]
		if val == "" {
			val = m[3]
		}
		if val == "" {
			val = m[4]
		}
		attrs[key] = val
	}
	return attrs
}

func isIconRel(rel string) bool {
	for _, token := range strings.Fields(rel) {
		if token == "icon" || token == "apple-touch-icon" || token == "apple-touch-icon-precomposed" {
			return true
		}
	}
	return false
}

func resolveHref(base *url.URL, href string) string {
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(ref)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

func parseMaxWidth(sizes string) int {
	if strings.EqualFold(strings.TrimSpace(sizes), "any") {
		return 512
	}
	maxW := 0
	for _, m := range sizeRe.FindAllStringSubmatch(sizes, -1) {
		if w, err := strconv.Atoi(m[1]); err == nil && w > maxW {
			maxW = w
		}
	}
	return maxW
}

func scoreCandidate(rel, typ, u string, width int) int {
	score := 0
	lower := strings.ToLower(u)
	switch {
	case strings.Contains(typ, "svg") || strings.HasSuffix(lower, ".svg"):
		score += 120
	case strings.Contains(typ, "png") || strings.HasSuffix(lower, ".png"):
		score += 100
	case strings.Contains(typ, "webp") || strings.HasSuffix(lower, ".webp"):
		score += 95
	case strings.Contains(typ, "icon") || strings.HasSuffix(lower, ".ico"):
		score += 60
	default:
		score += 50
	}

	if strings.Contains(rel, "apple-touch-icon") {
		score += 25
	} else if rel == "manifest" {
		score += 20
	} else if strings.Contains(rel, "icon") {
		score += 15
	}

	// Prefer crisp icons in the 64..512px sweet spot
	switch {
	case width >= 128 && width <= 512:
		score += 40
	case width >= 48:
		score += 25
	case width >= 32:
		score += 15
	}
	return score
}
