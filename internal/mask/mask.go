// Package mask hides secrets in text wrack prints. Snapshots keep the raw
// values because reverting needs them; only output is masked.
package mask

import (
	"regexp"
	"strings"
)

var (
	assignment = regexp.MustCompile(`(?i)([A-Za-z0-9_.\-]*(?:key|token|secret|passw(?:or)?d|pwd|credential|cookie|auth)[A-Za-z0-9_.\-]*)(\s*[=:]\s*|\s+)(["']?)([^\s"']+)`)
	knownToken = regexp.MustCompile(`\b(sk-[A-Za-z0-9_\-]{16,}|sk_(?:live|test)_[A-Za-z0-9]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_\-]{20,}|xox[abprs]-[A-Za-z0-9\-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_\-]{30,}|npm_[A-Za-z0-9]{30,})`)
	urlCreds   = regexp.MustCompile(`(://[^/\s:@]+:)([^@\s/]+)(@)`)
)

func Text(s string) string {
	s = urlCreds.ReplaceAllString(s, "${1}****${3}")
	s = assignment.ReplaceAllStringFunc(s, func(m string) string {
		parts := assignment.FindStringSubmatch(m)
		name, value := strings.ToLower(parts[1]), parts[4]
		if strings.HasSuffix(name, "helper") || strings.HasPrefix(value, "$") || value == "****" {
			return m
		}
		return parts[1] + parts[2] + parts[3] + hide(value)
	})
	return knownToken.ReplaceAllStringFunc(s, hide)
}

func hide(v string) string {
	if strings.HasSuffix(v, "****") {
		return v
	}
	if len(v) <= 8 {
		return "****"
	}
	return v[:4] + "****"
}
