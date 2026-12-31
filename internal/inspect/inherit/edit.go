package inherit

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/uozi-tech/cosy"
)

// ValidateEdit validates content, which Nginx UI made from the site or stream
// file at path by changing something else than its logs, before it is written
// there. block is http for a site and stream for a stream. The rules are those
// of a save without the step-up, except that a log inspection copied into the
// file may stay, see validateKept.
//
// The caller holds the apply lock, so the file is the one that content
// replaces. Content of a request must never be passed.
func ValidateEdit(path, block, content string) error {
	refusal := config.ValidateConfigFile(path, content)
	if !isRestricted(refusal) {
		return refusal
	}
	current, err := nginx.ReadFile(path)
	if err != nil {
		return refusal
	}
	return validateKept(path, path, block, string(current), content, refusal)
}

// ValidateCopy is ValidateEdit for the content of the file at source, about to
// be written to the new file at path as it is.
func ValidateCopy(path, source, block, content string) error {
	refusal := config.ValidateConfigFile(path, content)
	if !isRestricted(refusal) {
		return refusal
	}
	return validateKept(path, source, block, content, content, refusal)
}

func isRestricted(err error) bool {
	_, ok := errors.AsType[*config.RestrictedDirectiveError](err)
	return ok
}

// validateKept decides about content that an ordinary save refuses with
// refusal. current is what the file at source holds now.
//
// The only statements it accepts beyond a save are those that are both a copy
// in current and in effect in nginx.conf by the test that lets inspection make
// the copy. nginx writes these logs already, so keeping one opens no path. The
// marker of a copy alone proves nothing, since a person can type it. content
// must hold the access_log directives of current unchanged and in the same
// blocks. Anything unclear leaves the refusal.
func validateKept(path, source, block, current, content string, refusal error) error {
	copies, err := copiesIn(current)
	if err != nil || len(copies) == 0 {
		return refusal
	}
	before, err := accessLogs(current)
	if err != nil {
		return refusal
	}
	after, err := accessLogs(content)
	if err != nil || !slices.Equal(before, after) {
		return refusal
	}

	entry := nginx.GetConfEntryPath()
	if logs, err := Read(source, block); err == nil {
		kept := slices.DeleteFunc(slices.Clone(copies), func(line string) bool {
			return !slices.Contains(logs.InEffect, line)
		})
		if len(kept) > 0 {
			refusal = config.ValidateDerivedConfigFile(path, []byte(content), entry, []byte(strings.Join(kept, "\n")))
			if refusal == nil {
				return nil
			}
		}
	}
	// This only chooses the message: when nothing but the copies is refused,
	// turning inspection off helps, since that takes them out.
	if config.ValidateDerivedConfigFile(path, []byte(content), entry, []byte(strings.Join(copies, "\n"))) == nil {
		return copyRefused(refusal)
	}
	return refusal
}

// copyRefused is refusal, of a copied log, with what helps.
func copyRefused(refusal error) error {
	refused, ok := errors.AsType[*cosy.Error](refusal)
	if !ok || len(refused.Params) < 2 {
		return refusal
	}
	return cosy.WrapErrorWithParams(config.ErrCopiedLogNotAllowed, refused.Params[1])
}

// copiesIn returns the access_log directives inspection copied into the
// inspected servers of a file and nobody changed since: each has the marker
// with the same directive on the line above it.
func copiesIn(content string) ([]string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, err
	}
	var copies []string
	for _, server := range textedit.ServerBlocks(roots) {
		if !slices.ContainsFunc(server.Children, IsInspectLog) {
			continue
		}
		for _, st := range server.Children {
			if st.Name != "access_log" || st.HasBody() {
				continue
			}
			line, exact := logLine(st)
			if exact && lineAbove(content, st.Start) == CopyMarker+line {
				copies = append(copies, line)
			}
		}
	}
	return copies, nil
}

// lineAbove returns the line above the one that offset is on, trimmed.
func lineAbove(content string, offset int) string {
	above, _, found := cutLast(content[:offset], "\n")
	if !found {
		return ""
	}
	if _, line, found := cutLast(above, "\n"); found {
		return strings.TrimSpace(line)
	}
	return strings.TrimSpace(above)
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

// accessLogs lists the access_log directives of a file in order, each with the
// blocks it is in. Servers are told apart by their number.
func accessLogs(content string) ([]string, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, err
	}
	var logs []string
	servers := 0
	var walk func(statements []*textedit.Statement, blocks string)
	walk = func(statements []*textedit.Statement, blocks string) {
		for _, st := range statements {
			words := st.Name + " " + strings.Join(st.RawArgs, " ")
			switch {
			case st.HasBody():
				if st.Name == "server" {
					servers++
					words += strconv.Itoa(servers)
				}
				walk(st.Children, blocks+words+" { ")
			case strings.EqualFold(st.Name, "access_log"):
				logs = append(logs, blocks+words)
			}
		}
	}
	walk(roots, "")
	return logs, nil
}
