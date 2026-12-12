package intel

import (
	"bytes"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxExtractedBytes = 64 * 1024

var (
	reURL   = regexp.MustCompile(`https?://[^\s<>"'\)\]]+`)
	reEmail = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	rePhone = regexp.MustCompile(`(?:\+\d{1,3}[\s.-]?)?(?:\(\d{2,4}\)[\s.-]?|\d{3}[\s.-])\d{3,4}[\s.-]\d{4}\b`)
	reDate  = regexp.MustCompile(`\b(?:\d{4}-\d{2}-\d{2}|(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)[a-z]*\s+\d{1,2}(?:,\s*\d{4})?)\b`)
)

// AnalysisResult holds locally recognized structured entities, tag hints, and an extractive summary.
type AnalysisResult struct {
	URLs          []string `json:"urls"`
	Emails        []string `json:"emails"`
	Phones        []string `json:"phones"`
	Dates         []string `json:"dates"`
	SuggestedTags []string `json:"suggestedTags"`
	Summary       string   `json:"summary"`
}

// AnalyzeText runs purely local deterministic entity recognition and categorization on text/metadata.
func AnalyzeText(title, body, kind string) AnalysisResult {
	combined := strings.TrimSpace(title + "\n" + body)
	res := AnalysisResult{
		URLs:          dedupSlice(filterValidHTTPURLs(reURL.FindAllString(combined, 12))),
		Emails:        dedupSlice(reEmail.FindAllString(combined, 12)),
		Phones:        dedupSlice(rePhone.FindAllString(combined, 12)),
		Dates:         dedupSlice(reDate.FindAllString(combined, 12)),
		SuggestedTags: []string{},
		Summary:       extractSummary(body, title),
	}

	tagSet := make(map[string]struct{})
	addTag := func(t string) {
		if t != "" {
			tagSet[t] = struct{}{}
		}
	}
	if len(res.URLs) > 0 || kind == "url" {
		addTag("link")
	}
	if len(res.Emails) > 0 || len(res.Phones) > 0 {
		addTag("contact")
	}
	if len(res.Dates) > 0 {
		addTag("schedule")
	}
	if kind == "code" || strings.Contains(combined, "func ") || strings.Contains(combined, "import ") || strings.Contains(combined, "SELECT ") {
		addTag("code")
	}
	if kind == "document" {
		addTag("document")
	}
	if kind == "image" {
		addTag("image")
	}
	low := strings.ToLower(combined)
	if strings.Contains(low, "invoice") || strings.Contains(low, "receipt") || strings.Contains(low, "payment") {
		addTag("finance")
	}
	if strings.Contains(low, "todo") || strings.Contains(low, "action item") || strings.Contains(low, "follow up") {
		addTag("action")
	}

	for t := range tagSet {
		res.SuggestedTags = append(res.SuggestedTags, t)
	}
	return res
}

// IsExtractableTextFile checks whether relPath/localPath has an allowlisted plain-text extension.
func IsExtractableTextFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".md", ".csv", ".tsv", ".json", ".yaml", ".yml", ".toml", ".log",
		".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".kt", ".java", ".rs", ".sql", ".sh", ".xml", ".html", ".css":
		return true
	default:
		return false
	}
}

// SanitizeIndexText bounds sender-provided searchable text (e.g. on-device OCR) to
// MaxExtractedBytes, drops invalid UTF-8 and NUL/control bytes (keeping \n and \t),
// and never splits a multi-byte rune. The result is only ever indexed, never executed.
func SanitizeIndexText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(s), MaxExtractedBytes))
	for _, r := range s {
		if r == utf8.RuneError || (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > MaxExtractedBytes {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// ExtractTextFromFile safely reads up to MaxExtractedBytes of valid UTF-8 text from an allowlisted file.
func ExtractTextFromFile(localPath string) string {
	if localPath == "" || !IsExtractableTextFile(localPath) {
		return ""
	}
	info, err := os.Lstat(localPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(localPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, MaxExtractedBytes))
	if err != nil || len(buf) == 0 || bytes.Contains(buf, []byte{0}) {
		return ""
	}
	if !utf8.Valid(buf) {
		return ""
	}
	return strings.TrimSpace(string(buf))
}

func filterValidHTTPURLs(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		trimmed := strings.TrimRight(s, ".,;:")
		u, err := url.Parse(trimmed)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func dedupSlice(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func extractSummary(body, fallback string) string {
	src := strings.TrimSpace(body)
	if src == "" {
		return strings.TrimSpace(fallback)
	}
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if len(t) > 160 {
			return t[:160] + "..."
		}
		return t
	}
	return strings.TrimSpace(fallback)
}
