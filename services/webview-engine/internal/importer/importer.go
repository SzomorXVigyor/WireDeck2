package importer

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// FormatMetadata describes a registered register-table file format exposed to the UI.
type FormatMetadata struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Extensions  []string `json:"extensions"`
	Protocol    string   `json:"protocol"`
}

// ParsedRegister is a single protocol-normalized register candidate parsed from an uploaded file.
type ParsedRegister struct {
	Line               int            `json:"line"`
	Name               string         `json:"name"`
	SlaveHint          string         `json:"-"`
	ProtocolAttributes map[string]any `json:"protocolAttributes"`
	Description        string         `json:"description,omitempty"`
}

// ParseResult holds all parsed registers plus skipped-row counts and non-fatal parser warnings.
type ParseResult struct {
	Registers []ParsedRegister
	Skipped   int
	Warnings  []string
}

// FormatProcessor parses a vendor/tool register export file into generic WireDeck register candidates.
// Add new file formats by implementing this interface and registering them in NewDefaultRegistry.
type FormatProcessor interface {
	Metadata() FormatMetadata
	Parse(content []byte) (*ParseResult, error)
}

// Registry holds all code-registered register import format processors.
type Registry struct {
	order []string
	byID  map[string]FormatProcessor
}

func NewRegistry(processors ...FormatProcessor) *Registry {
	r := &Registry{
		byID: make(map[string]FormatProcessor, len(processors)),
	}
	for _, p := range processors {
		r.Register(p)
	}
	return r
}

// NewDefaultRegistry returns a registry preloaded with all supported register import formats.
func NewDefaultRegistry() *Registry {
	return NewRegistry(
		NewControlCoreProcessor(),
	)
}

func (r *Registry) Register(p FormatProcessor) {
	if p == nil {
		return
	}
	id := p.Metadata().ID
	if _, exists := r.byID[id]; !exists {
		r.order = append(r.order, id)
	}
	r.byID[id] = p
}

func (r *Registry) Get(id string) (FormatProcessor, bool) {
	p, ok := r.byID[id]
	return p, ok
}

func (r *Registry) List() []FormatMetadata {
	out := make([]FormatMetadata, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.byID[id].Metadata())
	}
	return out
}

// TruncateUTF8Bytes truncates s on a valid UTF-8 rune boundary so len(out) <= maxBytes.
func TruncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	end := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		end = i
	}
	// Check if the rune starting at end also fits.
	if end < len(s) {
		_, size := utf8.DecodeRuneInString(s[end:])
		if end+size <= maxBytes {
			end += size
		}
	}
	return strings.TrimSpace(s[:end])
}

// ResolveUniqueName returns a unique register name not present in taken (and records it in taken).
// When baseName collides, it first appends " (<disambigHint>)" if provided, and then " #2", " #3", ...
// while keeping the final byte length <= maxBytes. next remembers the last number used per name across calls.
func ResolveUniqueName(baseName, disambigHint string, taken map[string]struct{}, next map[string]int, maxBytes int) (string, bool) {
	base := TruncateUTF8Bytes(strings.TrimSpace(baseName), maxBytes)
	if base == "" {
		base = "Register"
	}
	if _, exists := taken[base]; !exists {
		taken[base] = struct{}{}
		return base, false
	}

	prefix := base
	if hint := strings.TrimSpace(disambigHint); hint != "" {
		suffix := fmt.Sprintf(" (%s)", hint)
		candidate := appendWithLimit(base, suffix, maxBytes)
		if _, exists := taken[candidate]; !exists {
			taken[candidate] = struct{}{}
			return candidate, true
		}
		prefix = candidate
	}

	// Resume counting where this name left off, so n equal names cost n steps instead of n*n.
	key := TruncateUTF8Bytes(prefix, maxBytes-8)
	for n := max(next[key], 2); ; n++ {
		suffix := fmt.Sprintf(" #%d", n)
		candidate := appendWithLimit(prefix, suffix, maxBytes)
		if _, exists := taken[candidate]; !exists {
			taken[candidate] = struct{}{}
			next[key] = n + 1
			return candidate, true
		}
	}
}

func appendWithLimit(base, suffix string, maxBytes int) string {
	if len(base)+len(suffix) <= maxBytes {
		return base + suffix
	}
	avail := maxBytes - len(suffix)
	if avail < 1 {
		return TruncateUTF8Bytes(suffix, maxBytes)
	}
	trimmed := TruncateUTF8Bytes(base, avail)
	if trimmed == "" {
		trimmed = "R"
	}
	return trimmed + suffix
}
