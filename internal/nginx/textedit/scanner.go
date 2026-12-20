package textedit

import (
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/edit"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/lua"
)

// ErrSyntax is returned when an Nginx configuration cannot be tokenized or
// balanced into statements.
var ErrSyntax = edit.ErrSyntax

// Statement is one directive of an Nginx configuration together with the byte
// offsets it occupies in the source text.
type Statement = edit.Statement

// Comment is a single comment line directly preceding a statement.
type Comment = edit.Comment

// Parse parses src into a statement tree whose byte offsets are relative to src.
func Parse(src string) ([]*Statement, error) {
	return edit.Parse(src)
}

// Walk calls fn for every statement in roots and their descendants in
// pre-order.
func Walk(roots []*Statement, fn func(*Statement)) {
	edit.Walk(roots, fn)
}

// ServerBlocks returns the server blocks of a site or stream file. Server
// blocks usually sit at the top level, but a file may also wrap them in an
// http or stream block.
func ServerBlocks(roots []*Statement) []*Statement {
	return edit.ServerBlocks(roots)
}

// LocationBlocks returns the location blocks directly inside a server.
func LocationBlocks(server *Statement) []*Statement {
	return edit.LocationBlocks(server)
}

// LocationPath joins the modifier and URI of a location the way the site
// editor displays them.
func LocationPath(location *Statement) string {
	return edit.LocationPath(location)
}

// SkipLuaBlock skips the body of a *_by_lua_block starting at pos (right after
// the opening '{').
func SkipLuaBlock(src string, pos int) (end int, nextPos int, ok bool) {
	return lua.ScanBlock(src, pos)
}
