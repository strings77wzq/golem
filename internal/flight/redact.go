package flight

import (
	"regexp"
	"unicode/utf8"
)

const maxCell = 512

var (
	privateColumn = regexp.MustCompile(`(?i)email|phone|mobile|passwd|password|secret|token|ssn|id_card|credit_card|api_key`)
	privateValue  = regexp.MustCompile(`(?i)[^\s@]+@[^\s@]+\.[^\s@]+|\b(1[3-9]\d{9}|\d{3}-\d{2}-\d{4}|\d{17}[\dx]|(?:\d[ -]?){12,18}\d)\b|bearer\s+\S+|(?:sk-|ghp_)[\w-]{12,}|eyJ[\w-]+\.[\w-]+\.[\w-]+`)
)

// maskedAliases tracks direct column renames of sensitive columns (e.g. SELECT secret AS note).
// This is a conservative heuristic, not full SQL expression lineage.
type maskedAliases map[string]bool

func masked(value any, sensitive bool) (any, bool, bool) {
	if value == nil {
		return nil, false, false
	}
	text, ok := value.(string)
	_, blob := value.([]byte)
	if sensitive || blob || (ok && privateValue.MatchString(text)) {
		return "[REDACTED]", true, false
	}
	if ok && len(text) > maxCell && utf8.RuneCountInString(text) > maxCell {
		return string([]rune(text)[:maxCell-1]) + "…", false, true
	}
	return value, false, false
}
