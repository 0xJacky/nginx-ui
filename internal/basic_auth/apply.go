package basic_auth

import (
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/uozi-tech/cosy"
)

// Modes of a server block or a location.
//
// A server asks for no password or uses a managed file. A location inherits
// the server, asks for none, uses its own file, or is kept open for ACME
// challenges by Nginx UI. Anything else, such as a password file Nginx UI does
// not manage, is manual: it is shown but never rewritten.
const (
	ModeOff     = "off"
	ModeInherit = "inherit"
	ModeFile    = "file"
	ModeACME    = "acme"
	ModeManual  = "manual"
)

const (
	directiveRealm    = "auth_basic"
	directiveUserFile = "auth_basic_user_file"

	defaultRealm = `"Restricted"`
)

// ACMEMarker precedes the directive Nginx UI adds to an ACME challenge
// location of a protected server, so the exception can be removed again.
const ACMEMarker = "# nginx-ui: no password for the ACME challenge"

const acmeChallengePath = "/.well-known/acme-challenge"

// ServerState is the basic auth state of one server block.
type ServerState struct {
	Index      int             `json:"index"`
	ServerName string          `json:"server_name"`
	Mode       string          `json:"mode"`
	Slug       string          `json:"slug,omitempty"`
	Locations  []LocationState `json:"locations"`
}

// LocationState is the basic auth state of one location.
type LocationState struct {
	Index int    `json:"index"`
	Path  string `json:"path"`
	Mode  string `json:"mode"`
	Slug  string `json:"slug,omitempty"`
}

// Change sets the mode of a server block or, when Location is set, of one of
// its locations. Indexes follow the order of the configuration.
type Change struct {
	Server   int    `json:"server"`
	Location *int   `json:"location,omitempty"`
	Mode     string `json:"mode"`
	Slug     string `json:"slug,omitempty"`
}

// directive is an auth directive with its parameter as written in the file.
type directive struct {
	name, param string
}

func unquote(param string) string {
	param = strings.TrimSpace(param)
	if len(param) >= 2 && (param[0] == '"' || param[0] == '\'') && param[len(param)-1] == param[0] {
		return param[1 : len(param)-1]
	}
	return param
}

// inspect derives the mode from the auth directives directly inside a block.
// realm is the parameter of auth_basic when a managed file is in use.
func inspect(directives []directive, acme bool, none string) (mode, slug, realm string) {
	var realms, files []string
	for _, d := range directives {
		if d.name == directiveRealm {
			realms = append(realms, d.param)
		} else {
			files = append(files, d.param)
		}
	}
	switch {
	case len(realms) == 0 && len(files) == 0:
		return none, "", ""
	case len(realms) == 1 && len(files) == 0 && unquote(realms[0]) == "off":
		if acme {
			return ModeACME, "", ""
		}
		return ModeOff, "", ""
	case len(realms) == 1 && len(files) == 1 && unquote(realms[0]) != "off":
		if slug, ok := SlugFromPath(unquote(files[0])); ok {
			return ModeFile, slug, realms[0]
		}
	}
	return ModeManual, "", ""
}

func isAuthDirective(name string) bool {
	return name == directiveRealm || name == directiveUserFile
}

// managed is the auth configuration of a block in the source text.
type managed struct {
	mode, slug, realm string
	statements        []*textedit.Statement
}

func inspectText(content string, children []*textedit.Statement, none string) managed {
	var m managed
	var directives []directive
	acme := false
	for _, st := range children {
		if !isAuthDirective(st.Name) {
			continue
		}
		text := strings.TrimSuffix(strings.TrimPrefix(content[st.Start:st.End], st.Name), ";")
		directives = append(directives, directive{st.Name, strings.TrimSpace(text)})
		m.statements = append(m.statements, st)
		for _, c := range st.Comments {
			acme = acme || strings.TrimSpace(c.Text) == ACMEMarker
		}
	}
	m.mode, m.slug, m.realm = inspect(directives, acme, none)
	return m
}

func (m managed) spans() []textedit.Span {
	var spans []textedit.Span
	for _, st := range m.statements {
		spans = append(spans, textedit.Span{Start: st.Start, End: st.End})
		for _, c := range st.Comments {
			if strings.TrimSpace(c.Text) == ACMEMarker {
				spans = append(spans, textedit.Span{Start: c.Start, End: c.End})
			}
		}
	}
	return spans
}

func parse(content string) ([]*textedit.Statement, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, ErrConfigSyntax
	}
	return roots, nil
}

func serverName(children []*textedit.Statement) string {
	for _, st := range children {
		if st.Name == "server_name" {
			return strings.Join(st.Args, " ")
		}
	}
	return ""
}

func isACMEPath(path string) bool {
	return strings.Contains(path, acmeChallengePath)
}

func validateChange(change Change) error {
	switch change.Mode {
	case ModeOff:
		return nil
	case ModeFile:
		if !ValidSlug(change.Slug) {
			return ErrInvalidSlug
		}
		return nil
	case ModeInherit:
		if change.Location != nil {
			return nil
		}
	}
	return cosy.WrapErrorWithParams(ErrInvalidMode, change.Mode)
}

// targetDirectives returns the directives that express a change. A realm the
// user chose is kept when only the file changes.
func targetDirectives(change Change, realm string) []directive {
	switch {
	case change.Mode == ModeFile:
		if realm == "" {
			realm = defaultRealm
		}
		return []directive{{directiveRealm, realm}, {directiveUserFile, DirectivePath(change.Slug)}}
	case change.Mode == ModeOff && change.Location != nil:
		return []directive{{directiveRealm, ModeOff}}
	}
	return nil
}

func lines(directives []directive) []string {
	result := make([]string, 0, len(directives))
	for _, d := range directives {
		result = append(result, d.name+" "+d.param+";")
	}
	return result
}

// rewriteBody applies a change to the text of one block. locate finds the
// block in freshly parsed content; a nil block is the whole text.
func rewriteBody(content, label string, change Change, locate func(string) (*textedit.Statement, []*textedit.Statement, error)) (string, error) {
	_, children, err := locate(content)
	if err != nil {
		return "", err
	}
	current := inspectText(content, children, ModeOff)
	if current.mode == ModeManual {
		return "", cosy.WrapErrorWithParams(ErrManualRules, label)
	}
	content = textedit.RemoveSpans(content, current.spans())
	target := targetDirectives(change, current.realm)
	if len(target) == 0 {
		return content, nil
	}
	block, children, err := locate(content)
	if err != nil {
		return "", err
	}
	var anchor *textedit.Statement
	if change.Location == nil {
		anchor = serverAnchor(children)
	}
	if block == nil {
		block = &textedit.Statement{BodyEnd: len(content), Children: children}
		return textedit.InsertLines(content, block, true, anchor, lines(target)), nil
	}
	return textedit.InsertLines(content, block, false, anchor, lines(target)), nil
}

// serverAnchor picks the directive the server level directives follow: the
// server name, otherwise the last listen directive.
func serverAnchor(children []*textedit.Statement) *textedit.Statement {
	var anchor *textedit.Statement
	for _, st := range children {
		if st.Name == "server_name" {
			return st
		}
		if st.Name == "listen" {
			anchor = st
		}
	}
	return anchor
}

// ---- text mode -------------------------------------------------------------

// State reports the basic auth state of every server block of a site file.
func State(content string) ([]ServerState, error) {
	roots, err := parse(content)
	if err != nil {
		return nil, err
	}
	states := []ServerState{}
	for i, server := range textedit.ServerBlocks(roots) {
		m := inspectText(content, server.Children, ModeOff)
		state := ServerState{
			Index: i, ServerName: serverName(server.Children),
			Mode: m.mode, Slug: m.slug, Locations: []LocationState{},
		}
		for j, location := range textedit.LocationBlocks(server) {
			m := inspectText(content, location.Children, ModeInherit)
			state.Locations = append(state.Locations, LocationState{
				Index: j, Path: textedit.LocationPath(location), Mode: m.mode, Slug: m.slug,
			})
		}
		states = append(states, state)
	}
	return states, nil
}

// Apply rewrites the auth directives of a site file. Every byte that does not
// belong to a managed directive is kept.
func Apply(content string, changes []Change) (string, error) {
	for _, change := range changes {
		if err := validateChange(change); err != nil {
			return "", err
		}
		label := "server " + strconv.Itoa(change.Server+1)
		if change.Location != nil {
			label += ", location " + strconv.Itoa(*change.Location+1)
		}
		var err error
		content, err = rewriteBody(content, label, change, func(text string) (*textedit.Statement, []*textedit.Statement, error) {
			block, err := locateBlock(text, change.Server, change.Location)
			if err != nil {
				return nil, nil, err
			}
			return block, block.Children, nil
		})
		if err != nil {
			return "", err
		}
	}

	states, err := State(content)
	if err != nil {
		return "", err
	}
	for _, server := range states {
		for _, location := range server.Locations {
			add, remove := acmeAction(server, location)
			if !add && !remove {
				continue
			}
			block, err := locateBlock(content, server.Index, &location.Index)
			if err != nil {
				return "", err
			}
			if add {
				content = textedit.InsertLines(content, block, false, nil, acmeLines())
			} else {
				content = textedit.RemoveSpans(content, inspectText(content, block.Children, ModeInherit).spans())
			}
		}
	}
	return content, nil
}

// acmeAction decides whether the challenge location of a server needs the
// exception that keeps certificate renewals working, or no longer needs it.
func acmeAction(server ServerState, location LocationState) (add, remove bool) {
	if !isACMEPath(location.Path) {
		return false, false
	}
	protected := server.Mode == ModeFile
	return protected && location.Mode == ModeInherit, !protected && location.Mode == ModeACME
}

func acmeLines() []string {
	return []string{ACMEMarker, directiveRealm + " " + ModeOff + ";"}
}

func locateBlock(content string, server int, location *int) (*textedit.Statement, error) {
	roots, err := parse(content)
	if err != nil {
		return nil, err
	}
	servers := textedit.ServerBlocks(roots)
	if server < 0 || server >= len(servers) {
		return nil, cosy.WrapErrorWithParams(ErrServerNotFound, strconv.Itoa(server+1))
	}
	if location == nil {
		return servers[server], nil
	}
	locations := textedit.LocationBlocks(servers[server])
	if *location < 0 || *location >= len(locations) {
		return nil, cosy.WrapErrorWithParams(ErrLocationNotFound, strconv.Itoa(*location+1), strconv.Itoa(server+1))
	}
	return locations[*location], nil
}

// ---- basic mode ------------------------------------------------------------

func inspectDirectives(server *nginx.NgxServer) (mode, slug, realm string) {
	var directives []directive
	for _, d := range server.Directives {
		if isAuthDirective(d.Directive) {
			directives = append(directives, directive{d.Directive, strings.TrimSuffix(strings.TrimSpace(d.Params), ";")})
		}
	}
	return inspect(directives, false, ModeOff)
}

// StateOf reports the basic auth state of a basic mode editor configuration.
func StateOf(cfg *nginx.NgxConfig) ([]ServerState, error) {
	states := []ServerState{}
	for i, server := range cfg.Servers {
		state := ServerState{Index: i, Locations: []LocationState{}}
		state.Mode, state.Slug, _ = inspectDirectives(server)
		for _, d := range server.Directives {
			if d.Directive == "server_name" {
				state.ServerName = strings.TrimSpace(d.Params)
				break
			}
		}
		for j, location := range server.Locations {
			roots, err := parse(location.Content)
			if err != nil {
				return nil, err
			}
			m := inspectText(location.Content, roots, ModeInherit)
			state.Locations = append(state.Locations, LocationState{Index: j, Path: location.Path, Mode: m.mode, Slug: m.slug})
		}
		states = append(states, state)
	}
	return states, nil
}

// ApplyTo rewrites the auth directives of a basic mode editor configuration
// in place.
func ApplyTo(cfg *nginx.NgxConfig, changes []Change) error {
	for _, change := range changes {
		if err := validateChange(change); err != nil {
			return err
		}
		if change.Server < 0 || change.Server >= len(cfg.Servers) {
			return cosy.WrapErrorWithParams(ErrServerNotFound, strconv.Itoa(change.Server+1))
		}
		server := cfg.Servers[change.Server]
		if change.Location == nil {
			if err := applyToServer(server, change); err != nil {
				return err
			}
			continue
		}
		idx := *change.Location
		if idx < 0 || idx >= len(server.Locations) {
			return cosy.WrapErrorWithParams(ErrLocationNotFound, strconv.Itoa(idx+1), strconv.Itoa(change.Server+1))
		}
		location := server.Locations[idx]
		content, err := rewriteBody(location.Content, "location "+location.Path, change,
			func(text string) (*textedit.Statement, []*textedit.Statement, error) {
				roots, err := parse(text)
				return nil, roots, err
			})
		if err != nil {
			return err
		}
		location.Content = content
	}

	states, err := StateOf(cfg)
	if err != nil {
		return err
	}
	for _, server := range states {
		for _, location := range server.Locations {
			target := cfg.Servers[server.Index].Locations[location.Index]
			add, remove := acmeAction(server, location)
			switch {
			case add:
				target.Content = strings.Join(acmeLines(), "\n") + "\n" + target.Content
			case remove:
				roots, err := parse(target.Content)
				if err != nil {
					return err
				}
				target.Content = textedit.RemoveSpans(target.Content, inspectText(target.Content, roots, ModeInherit).spans())
			}
		}
	}
	return nil
}

func applyToServer(server *nginx.NgxServer, change Change) error {
	mode, _, realm := inspectDirectives(server)
	if mode == ModeManual {
		return cosy.WrapErrorWithParams(ErrManualRules, "server "+strconv.Itoa(change.Server+1))
	}
	kept := make([]*nginx.NgxDirective, 0, len(server.Directives)+2)
	for _, d := range server.Directives {
		if !isAuthDirective(d.Directive) {
			kept = append(kept, d)
		}
	}
	at := 0
	for i, d := range kept {
		if d.Directive == "server_name" {
			at = i + 1
			break
		}
		if d.Directive == "listen" {
			at = i + 1
		}
	}
	var added []*nginx.NgxDirective
	for _, d := range targetDirectives(change, realm) {
		added = append(added, &nginx.NgxDirective{Directive: d.name, Params: d.param})
	}
	server.Directives = append(kept[:at:at], append(added, kept[at:]...)...)
	return nil
}
