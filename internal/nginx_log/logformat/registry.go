package logformat

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
)

// configFormats is what one configuration file says about access logs.
type configFormats struct {
	// extractors maps the names of the formats the file defines. The value is
	// nil for a format that does not record the upstream servers.
	extractors map[string]*Extractor
	// logs maps the access logs the file declares to their format names.
	logs map[string][]string
}

var (
	registryMu sync.RWMutex
	registry   = map[string]configFormats{}

	// offered is tried for every log: its labels identify it, so its lines are
	// understood even when the configuration cannot be read or has changed.
	offered = mustCompile(UpstreamFormat)
)

func mustCompile(format string) *Extractor {
	e, ok := Compile(format)
	if !ok {
		panic("logformat: the offered format does not compile")
	}
	return e
}

// ScanConfig records the log formats a configuration file defines and uses,
// replacing what an earlier version of the file said. Relative log paths are
// resolved against prefix, the way nginx does.
func ScanConfig(prefix, configFile string, content []byte) {
	formats := parseConfig(prefix, string(content))

	registryMu.Lock()
	defer registryMu.Unlock()
	if len(formats.extractors) == 0 && len(formats.logs) == 0 {
		delete(registry, configFile)
		return
	}
	registry[configFile] = formats
}

func parseConfig(prefix, content string) configFormats {
	formats := configFormats{extractors: map[string]*Extractor{}, logs: map[string][]string{}}
	if !strings.Contains(content, "log_format") && !strings.Contains(content, "access_log") {
		return formats
	}
	// A file that is being edited may not parse to its end; what comes before
	// the mistake still counts.
	tokens, _ := lexer.ScanAll(content)
	var directive []string
	for _, token := range tokens {
		switch token.Kind {
		case lexer.Word:
			directive = append(directive, token.Value)
			continue
		case lexer.Comment:
			continue
		case lexer.Semicolon:
			formats.add(prefix, directive)
		}
		directive = directive[:0]
	}
	return formats
}

func (f configFormats) add(prefix string, directive []string) {
	if len(directive) < 3 {
		return
	}
	switch name := directive[1]; directive[0] {
	case "log_format":
		values := directive[2:]
		if escape, ok := strings.CutPrefix(values[0], "escape="); ok {
			// Without the default escaping a quote in a value cannot be told
			// from one of the format.
			if escape != "default" {
				f.extractors[name] = nil
				return
			}
			values = values[1:]
		}
		f.extractors[name] = nil
		if e, ok := Compile(strings.Join(values, "")); ok {
			f.extractors[name] = e
		}
	case "access_log":
		if !filepath.IsAbs(name) {
			name = filepath.Join(prefix, name)
		}
		if format := directive[2]; !slices.Contains(f.logs[name], format) {
			f.logs[name] = append(f.logs[name], format)
		}
	}
}

// ForLog returns the extractors for the lines of an access log.
func ForLog(path string) []*Extractor {
	return append(configured(path), offered)
}

// RecordsUpstream reports whether the configuration writes an access log with
// a format that names the upstream servers.
func RecordsUpstream(path string) bool {
	return len(configured(path)) > 0
}

func configured(path string) []*Extractor {
	registryMu.RLock()
	defer registryMu.RUnlock()

	var found []*Extractor
	for _, user := range registry {
		for _, name := range user.logs[path] {
			for _, definer := range registry {
				if e := definer.extractors[name]; e != nil {
					found = append(found, e)
				}
			}
		}
	}
	return found
}

// Extract reads the upstream values of a line with the first extractor that
// understands it.
func Extract(extractors []*Extractor, line string) (Upstream, bool) {
	for _, e := range extractors {
		if up, ok := e.Extract(line); ok {
			return up, true
		}
	}
	return Upstream{}, false
}
