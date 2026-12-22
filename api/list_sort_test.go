package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cosy sorts a list by any column of its model unless the list names the
// columns it can be sorted by. So every cosy list in the module has to name
// them: code that lists with cosy.Core calls SortableColumns as well, and a
// router built with cosy.Api calls it in its GetListHook.
func TestCosyListsNameTheirSortableColumns(t *testing.T) {
	listMethods := map[string]bool{"PagingList": true, "List": true, "ListAllData": true, "PagingListData": true}
	checked := 0

	// The tests of a package run in its directory, so the module root is one up.
	root := ".."
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "app" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		cosyName := ""
		for _, spec := range file.Imports {
			if importPath, _ := strconv.Unquote(spec.Path.Value); importPath == "github.com/uozi-tech/cosy" {
				cosyName = "cosy"
				if spec.Name != nil {
					cosyName = spec.Name.Name
				}
			}
		}
		if cosyName == "" {
			return nil
		}

		isSortableColumns := func(call *ast.CallExpr) bool {
			switch fun := call.Fun.(type) {
			case *ast.SelectorExpr:
				return fun.Sel.Name == "SortableColumns"
			case *ast.Ident:
				return fun.Name == "SortableColumns"
			}
			return false
		}
		// Each declaration is checked on its own: a function, or a package
		// level variable holding one.
		for _, decl := range file.Decls {
			var usesCore, usesAPI, lists, withoutList, names, namesInListHook bool
			ast.Inspect(decl, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.SelectorExpr:
					if pkg, ok := node.X.(*ast.Ident); ok && pkg.Name == cosyName {
						usesCore = usesCore || node.Sel.Name == "Core"
						usesAPI = usesAPI || node.Sel.Name == "Api"
					}
				case *ast.CallExpr:
					names = names || isSortableColumns(node)
					fun, ok := node.Fun.(*ast.SelectorExpr)
					if !ok {
						break
					}
					lists = lists || listMethods[fun.Sel.Name]
					withoutList = withoutList || fun.Sel.Name == "WithoutGetList"
					if fun.Sel.Name == "GetListHook" {
						for _, arg := range node.Args {
							ast.Inspect(arg, func(inner ast.Node) bool {
								if call, ok := inner.(*ast.CallExpr); ok && isSortableColumns(call) {
									namesInListHook = true
								}
								return true
							})
						}
					}
				}
				return true
			})

			name := "declaration"
			if function, ok := decl.(*ast.FuncDecl); ok {
				name = function.Name.Name
			}
			if usesAPI && !withoutList {
				checked++
				assert.True(t, namesInListHook, "%s: %s builds a cosy.Api list without naming the columns it can be "+
					"sorted by (api.SortableColumns in its GetListHook)", path, name)
			} else if usesCore && lists {
				checked++
				assert.True(t, names, "%s: %s lists with cosy.Core without naming the columns it can be sorted by "+
					"(api.SortableColumns)", path, name)
			}
		}
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, checked, "no cosy list found, so the walk looks in the wrong place")
}
