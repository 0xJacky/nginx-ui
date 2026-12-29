// Package logformat reads what an access log line says about the upstream
// servers that answered the request. The combined format says nothing about
// them, so this needs a log_format that records $upstream_addr: either the one
// offered here or one the configuration already has.
package logformat

import (
	"strings"
)

// UpstreamFormatName and UpstreamFormat are the log format Nginx UI offers. It
// starts like the combined format, so every tool that reads that one still
// works, and labels the values it adds.
const (
	UpstreamFormatName = "nginx_ui_upstream"
	UpstreamFormat     = `$remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent ` +
		`"$http_referer" "$http_user_agent" $request_time ` +
		`upstream_addr="$upstream_addr" upstream_status="$upstream_status" ` +
		`upstream_response_time="$upstream_response_time" upstream_bytes_received="$upstream_bytes_received"`
)

// UpstreamFormatDirective returns the format as a directive for the http block.
func UpstreamFormatDirective() string {
	var directive strings.Builder
	directive.WriteString("log_format " + UpstreamFormatName)
	rest := UpstreamFormat
	for _, start := range []string{`"$http_referer"`, "upstream_addr=", "upstream_response_time="} {
		part, tail, _ := strings.Cut(rest, start)
		directive.WriteString("\n    '" + part + "'")
		rest = start + tail
	}
	return directive.String() + "\n    '" + rest + "';"
}

// Upstream holds the upstream values of a line as nginx wrote them. A request
// that was passed to several servers has one value per server in each list;
// Split separates them.
type Upstream struct {
	Addr         string
	Status       string
	ResponseTime string
	// Bytes is $upstream_bytes_received or $upstream_response_length.
	Bytes string
}

// Split separates a list nginx wrote for an $upstream_* variable. Servers that
// were tried in turn are separated by commas, and the groups before and after
// an internal redirect by colons.
func Split(list string) []string {
	if list == "" || list == "-" {
		return nil
	}
	var values []string
	for group := range strings.SplitSeq(list, " : ") {
		for value := range strings.SplitSeq(group, ", ") {
			values = append(values, strings.TrimSpace(value))
		}
	}
	return values
}

// Extractor reads the upstream values from the lines of one log format.
type Extractor struct {
	prefix string
	fields []field
}

// field is a variable and the text up to the next one.
type field struct {
	variable string
	after    string
}

// Compile prepares a log_format for extraction. It reports false for a format
// that does not record $upstream_addr, or whose values cannot be told apart
// because two variables follow each other directly.
func Compile(format string) (*Extractor, bool) {
	if !strings.Contains(format, "upstream_addr") {
		return nil, false
	}
	e := &Extractor{}
	hasAddr := false
	literal := &e.prefix
	for format != "" {
		name, rest, ok := cutVariable(format)
		if !ok {
			*literal += format[:1]
			format = format[1:]
			continue
		}
		if len(e.fields) > 0 && *literal == "" {
			return nil, false
		}
		hasAddr = hasAddr || name == "upstream_addr"
		e.fields = append(e.fields, field{variable: name})
		literal = &e.fields[len(e.fields)-1].after
		format = rest
	}
	return e, hasAddr
}

// cutVariable splits a leading $name or ${name} off s.
func cutVariable(s string) (name, rest string, ok bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", s, false
	}
	s = s[1:]
	if s[0] == '{' {
		name, rest, ok = strings.Cut(s[1:], "}")
		return name, rest, ok
	}
	end := 0
	for end < len(s) && isNameByte(s[end]) {
		end++
	}
	return s[:end], s[end:], end > 0
}

func isNameByte(c byte) bool {
	return c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// Extract reads the upstream values of a line. It reports false when the line
// was not written with this format or no upstream server was involved.
func (e *Extractor) Extract(line string) (Upstream, bool) {
	var up Upstream
	rest, ok := strings.CutPrefix(line, e.prefix)
	if !ok {
		return up, false
	}
	for _, f := range e.fields {
		end := 0
		switch {
		case strings.HasPrefix(f.variable, "upstream_"):
			end = listEnd(rest, f.after)
		case f.after == "":
			end = len(rest)
		default:
			end = strings.Index(rest, f.after)
		}
		if end < 0 || !strings.HasPrefix(rest[end:], f.after) {
			return Upstream{}, false
		}
		value := rest[:end]
		rest = rest[end+len(f.after):]
		switch f.variable {
		case "upstream_addr":
			up.Addr = value
		case "upstream_status":
			up.Status = value
		case "upstream_response_time":
			up.ResponseTime = value
		case "upstream_bytes_received":
			up.Bytes = value
		case "upstream_response_length":
			if up.Bytes == "" {
				up.Bytes = value
			}
		}
	}
	if len(Split(up.Addr)) == 0 {
		return Upstream{}, false
	}
	return up, true
}

// listEnd returns where the list at the start of s ends. The separators
// contain spaces, so a list has to be followed value by value: the text after
// the variable may start with a space too.
func listEnd(s, after string) int {
	for pos := 0; ; {
		for pos < len(s) && s[pos] != ' ' && s[pos] != ',' && (after == "" || !strings.HasPrefix(s[pos:], after)) {
			pos++
		}
		if sep := s[pos:]; !strings.HasPrefix(sep, ", ") && !strings.HasPrefix(sep, " : ") {
			return pos
		}
		pos += strings.IndexByte(s[pos:], ' ') + 1
		if strings.HasPrefix(s[pos:], ": ") {
			pos += 2
		}
	}
}
