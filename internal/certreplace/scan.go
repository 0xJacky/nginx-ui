package certreplace

import (
	"path/filepath"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lexer"
)

// outsideServer is the server number of a pair that is not in a server block
// of the file itself.
const outsideServer = -1

// argument is the value of an ssl_certificate or ssl_certificate_key directive.
type argument struct {
	value string
	// statement is the directive in the scanned file, nil when it comes from a
	// file it includes.
	statement *textedit.Statement
}

// scannedPair is a certificate with the key Nginx uses for it.
type scannedPair struct {
	// server numbers the server blocks of the file in order, or outsideServer.
	server      int
	serverNames []string
	certificate argument
	key         *argument
}

// scope collects the certificates and keys of one block. Nginx pairs the n-th
// certificate of a block with its n-th key, including the ones that come from
// included files.
type scope struct {
	certificates []argument
	keys         []argument
	names        []string
}

func (s *scope) add(name string, args []string, statement *textedit.Statement) {
	switch name {
	case "ssl_certificate":
		s.certificates = append(s.certificates, argument{value: strings.Join(args, " "), statement: statement})
	case "ssl_certificate_key":
		s.keys = append(s.keys, argument{value: strings.Join(args, " "), statement: statement})
	case "server_name":
		s.names = append(s.names, args...)
	}
}

func (s *scope) pairs(server int) []scannedPair {
	pairs := make([]scannedPair, 0, len(s.certificates))
	for i, certificate := range s.certificates {
		pair := scannedPair{server: server, serverNames: s.names, certificate: certificate}
		if i < len(s.keys) {
			pair.key = &s.keys[i]
		}
		pairs = append(pairs, pair)
	}
	return pairs
}

// scanPairs returns the certificate pairs a site or stream file loads, the ones
// of its included files among them, in a stable order.
func scanPairs(content string) ([]scannedPair, error) {
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, err
	}

	var pairs []scannedPair
	for _, statements := range containers(roots) {
		direct := &scope{}
		for _, statement := range statements {
			if isInclude(statement) {
				included := &scope{}
				walkInclude(statement, func(name string, args []string, _ string) {
					included.add(name, args, nil)
				})
				// The names of several included server blocks cannot be told
				// apart here, and nothing in them is replaced anyway.
				included.names = nil
				pairs = append(pairs, included.pairs(outsideServer)...)
				continue
			}
			if !statement.HasBody() && statement.Name != "server_name" {
				direct.add(statement.Name, statement.Args, statement)
			}
		}
		pairs = append(pairs, direct.pairs(outsideServer)...)
	}

	for number, server := range textedit.ServerBlocks(roots) {
		block := &scope{}
		for _, statement := range server.Children {
			switch {
			case isInclude(statement):
				walkInclude(statement, func(name string, args []string, parent string) {
					if parent == "" {
						block.add(name, args, nil)
					}
				})
			case !statement.HasBody():
				block.add(statement.Name, statement.Args, statement)
			}
		}
		pairs = append(pairs, block.pairs(number)...)
	}
	return pairs, nil
}

// containers returns the statement lists server blocks can stand in: the file
// itself and every http or stream block in it.
func containers(roots []*textedit.Statement) [][]*textedit.Statement {
	lists := [][]*textedit.Statement{roots}
	for _, statement := range roots {
		if statement.HasBody() && (statement.Name == "http" || statement.Name == "stream") {
			lists = append(lists, containers(statement.Children)...)
		}
	}
	return lists
}

func isInclude(statement *textedit.Statement) bool {
	return statement.Name == "include" && !statement.HasBody() && len(statement.RawArgs) == 1
}

// walkInclude visits the statements of the files an include directive loads.
func walkInclude(statement *textedit.Statement, visit func(name string, args []string, parent string)) {
	config.IncludeWalk{
		Visit: func(words []string, block string, depth int) {
			if depth > 0 {
				visit(words[0], words[1:], block)
			}
		},
	}.Run("", []byte("include "+statement.RawArgs[0]+";"))
}

// resolvePath returns the file a directive value names, resolved like Nginx
// resolves it, and false for a value that is not the path of one file.
func resolvePath(value string) (string, bool) {
	if value == "" || strings.Contains(value, "$") {
		return "", false
	}
	for _, scheme := range []string{"data:", "engine:", "store:"} {
		if strings.HasPrefix(value, scheme) {
			return "", false
		}
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(nginx.GetConfPath(), value)
	}
	return filepath.Clean(value), true
}

// rewritePairs puts the certificate and key paths into the directives of the
// chosen pairs and leaves every other byte of content as it is.
func rewritePairs(content string, pairs []scannedPair, chosen map[int]bool, certPath, keyPath string) (string, error) {
	type replacement struct {
		start, end int
		text       string
	}
	var replacements []replacement
	replace := func(statement *textedit.Statement, value string) error {
		start, end, ok := argumentSpan(content, statement)
		if !ok {
			return textedit.ErrSyntax
		}
		text, err := nginx.RenderDirectiveValue(content[start:end], value)
		if err != nil {
			return err
		}
		replacements = append(replacements, replacement{start: start, end: end, text: text})
		return nil
	}

	for id, pair := range pairs {
		if !chosen[id] {
			continue
		}
		if pair.key == nil {
			return "", textedit.ErrSyntax
		}
		if err := replace(pair.certificate.statement, certPath); err != nil {
			return "", err
		}
		if err := replace(pair.key.statement, keyPath); err != nil {
			return "", err
		}
	}

	rewritten := content
	for len(replacements) > 0 {
		last := 0
		for i := range replacements {
			if replacements[i].start > replacements[last].start {
				last = i
			}
		}
		r := replacements[last]
		rewritten = rewritten[:r.start] + r.text + rewritten[r.end:]
		replacements = append(replacements[:last], replacements[last+1:]...)
	}

	if err := verifyRewrite(rewritten, pairs, chosen, certPath, keyPath); err != nil {
		return "", err
	}
	return rewritten, nil
}

// argumentSpan returns the byte range of the only argument of a directive.
func argumentSpan(content string, statement *textedit.Statement) (start, end int, ok bool) {
	if statement == nil || statement.HasBody() || len(statement.Args) != 1 {
		return 0, 0, false
	}
	lex := lexer.New(content[statement.Start:statement.End], lexer.Options{SkipComments: true})
	name, err := lex.Next()
	if err != nil || name.Kind != lexer.Word {
		return 0, 0, false
	}
	value, err := lex.Next()
	if err != nil || value.Kind != lexer.Word || value.Value != statement.Args[0] {
		return 0, 0, false
	}
	return statement.Start + value.Start, statement.Start + value.End, true
}

// verifyRewrite reads the rewritten file again and refuses it unless exactly
// the chosen pairs changed, whatever the paths and the quoting look like.
func verifyRewrite(rewritten string, before []scannedPair, chosen map[int]bool, certPath, keyPath string) error {
	after, err := scanPairs(rewritten)
	if err != nil {
		return err
	}
	if len(after) != len(before) {
		return textedit.ErrSyntax
	}
	for id := range before {
		wantCert, wantKey := before[id].certificate.value, ""
		if before[id].key != nil {
			wantKey = before[id].key.value
		}
		if chosen[id] {
			wantCert, wantKey = certPath, keyPath
		}
		gotKey := ""
		if after[id].key != nil {
			gotKey = after[id].key.value
		}
		if after[id].certificate.value != wantCert || gotKey != wantKey || after[id].server != before[id].server {
			return textedit.ErrSyntax
		}
	}
	return nil
}
