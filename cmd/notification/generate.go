//go:generate go run .
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/uozi-tech/cosy/logger"
)

// NotificationCall Structure for notification function calls
type NotificationCall struct {
	Type    string
	Title   string
	Content string
	Path    string
}

// notificationFuncs lists the notification package functions whose first two
// arguments are the title and content. Keep it in sync with
// internal/notification/notification.go, otherwise regeneration drops entries.
var notificationFuncs = map[string]bool{
	"Info":            true,
	"Error":           true,
	"ErrorWithResult": true,
	"Warning":         true,
	"Success":         true,
	"WarningTo":       true,
	"SuccessTo":       true,
	"Define":          true,
}

// Directories to exclude
var excludeDirs = []string{
	".devcontainer", ".github", ".idea", ".bun",
	".vscode", "app", "query", "tmp", "cmd", ".git", ".go", ".claude",
	".cunzhi-memory", ".cursor", ".github", ".idea",
	".vscode", ".bun",
}

// Main function
func main() {
	logger.Init("release")
	// Start scanning from the project root
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		logger.Error("Unable to get the current file")
		return
	}

	root := filepath.Join(filepath.Dir(file), "../../")
	var calls []NotificationCall

	// Scan all Go files
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip excluded directories. Only the part below the root counts:
		// the repository itself may sit in one of them, such as a worktree
		// under .claude/worktrees.
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		pathParts := strings.Split(rel, string(filepath.Separator))
		for _, excludeDir := range excludeDirs {
			for _, part := range pathParts {
				if part == excludeDir {
					if info.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
			}
		}

		// Only process Go files
		if !info.IsDir() && strings.HasSuffix(path, ".go") {
			findNotificationCalls(path, &calls)
		}

		return nil
	})

	if err != nil {
		logger.Errorf("Error walking the path: %v\n", err)
		return
	}

	// Generate a single TS file
	generateSingleTSFile(root, calls)

	logger.Infof("Found %d notification calls\n", len(calls))
}

// Find notification function calls in Go files
func findNotificationCalls(filePath string, calls *[]NotificationCall) {
	// Parse Go code
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
	if err != nil {
		logger.Errorf("Error parsing %s: %v\n", filePath, err)
		return
	}

	// Check if this file is in the notification package
	isNotificationPackage := strings.Contains(filePath, "internal/notification") ||
		strings.Contains(filePath, "notification/")

	// Notification contents are sometimes built by a small helper in the same
	// file, so collect the literals those helpers can return.
	localStringFuncs := collectStringReturningFuncs(node)

	// Traverse the AST to find function calls
	ast.Inspect(node, func(n ast.Node) bool {
		callExpr, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		var funcName string
		var isTargetCall bool

		// Check if it's a call to the notification package (notification.Info)
		if selExpr, ok := callExpr.Fun.(*ast.SelectorExpr); ok {
			if xident, ok := selExpr.X.(*ast.Ident); ok && xident.Name == "notification" {
				funcName = selExpr.Sel.Name
				isTargetCall = notificationFuncs[funcName]
			}
		} else if isNotificationPackage {
			// Check if it's a direct function call within the notification package (Info, Error, etc.)
			if ident, ok := callExpr.Fun.(*ast.Ident); ok {
				funcName = ident.Name
				isTargetCall = notificationFuncs[funcName]
			}
		}

		if isTargetCall {
			// Function must have at least two parameters (title, content)
			if len(callExpr.Args) >= 2 {
				titleArg := callExpr.Args[0]
				contentArg := callExpr.Args[1]

				title := getStringValue(titleArg)

				// A content argument may be a literal or a helper call, and a
				// helper can return one message per branch. Emit them all so
				// every variant reaches the translation catalog.
				for _, content := range resolveContents(contentArg, localStringFuncs) {
					*calls = append(*calls, NotificationCall{
						Type:    funcName,
						Title:   title,
						Content: content,
						Path:    filePath,
					})
				}
			}
		}

		return true
	})
}

// resolveContents returns every translatable message a content argument can
// produce: the literal itself, or the literals returned by a helper declared in
// the same file.
func resolveContents(expr ast.Expr, localStringFuncs map[string][]string) []string {
	if content := getStringValue(expr); content != "" && !isVariableOrFunctionCall(content) {
		return []string{content}
	}

	callExpr, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}

	ident, ok := callExpr.Fun.(*ast.Ident)
	if !ok {
		return nil
	}

	return localStringFuncs[ident.Name]
}

// collectStringReturningFuncs maps each top-level function in the file to the
// string literals it returns, so helper-built notification contents stay visible
// to the extractor.
func collectStringReturningFuncs(node *ast.File) map[string][]string {
	funcs := make(map[string][]string)

	for _, decl := range node.Decls {
		funcDecl, ok := decl.(*ast.FuncDecl)
		if !ok || funcDecl.Recv != nil || funcDecl.Body == nil {
			continue
		}

		var literals []string
		ast.Inspect(funcDecl.Body, func(n ast.Node) bool {
			returnStmt, ok := n.(*ast.ReturnStmt)
			if !ok {
				return true
			}

			for _, result := range returnStmt.Results {
				if content := getStringValue(result); content != "" && !isVariableOrFunctionCall(content) {
					literals = append(literals, content)
				}
			}

			return true
		})

		if len(literals) > 0 {
			funcs[funcDecl.Name.Name] = literals
		}
	}

	return funcs
}

// Check if the string is a variable name or function call
func isVariableOrFunctionCall(s string) bool {
	// Simple check: if the string doesn't contain spaces or quotes, it might be a variable name
	if !strings.Contains(s, " ") && !strings.Contains(s, "\"") && !strings.Contains(s, "'") {
		return true
	}

	// If it looks like a function call, e.g., err.Error()
	if strings.Contains(s, "(") && strings.Contains(s, ")") {
		return true
	}

	return false
}

// Get string value from AST node
func getStringValue(expr ast.Expr) string {
	// Direct string
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		// Return string without quotes
		return strings.Trim(lit.Value, "\"")
	}

	// Recover string value from source code expression
	var str strings.Builder
	if bin, ok := expr.(*ast.BinaryExpr); ok {
		// Handle string concatenation expression
		leftStr := getStringValue(bin.X)
		rightStr := getStringValue(bin.Y)
		str.WriteString(leftStr)
		str.WriteString(rightStr)
	}

	if str.Len() > 0 {
		return str.String()
	}

	// Return empty string if unable to parse as string
	return ""
}

// Generate a single TypeScript file
func generateSingleTSFile(root string, calls []NotificationCall) {
	// Create target directory
	targetDir := filepath.Join(root, "app/src/components/Notification")
	err := os.MkdirAll(targetDir, 0755)
	if err != nil {
		logger.Errorf("Error creating directory %s: %v\n", targetDir, err)
		return
	}

	// Create file name
	tsFilePath := filepath.Join(targetDir, "notifications.ts")

	// Prepare file content
	var content strings.Builder
	content.WriteString("// Auto-generated notification texts\n")
	content.WriteString("// Extracted from Go source code notification function calls\n")
	content.WriteString("/* eslint-disable ts/no-explicit-any */\n\n")
	content.WriteString("const notifications: Record<string, { title: () => string, content: (args: any) => string }> = {\n")

	// Track used keys to avoid duplicates
	usedKeys := make(map[string]bool)

	// Organize notifications by directory
	messagesByDir := make(map[string][]NotificationCall)
	for _, call := range calls {
		dir := filepath.Dir(call.Path)
		// Extract module name from directory path
		dirParts := strings.Split(dir, "/")
		moduleName := dirParts[len(dirParts)-1]
		if strings.HasPrefix(dir, "internal/") || strings.HasPrefix(dir, "api/") {
			messagesByDir[moduleName] = append(messagesByDir[moduleName], call)
		} else {
			messagesByDir["general"] = append(messagesByDir["general"], call)
		}
	}

	// Add comments for each module and write notifications
	for module, moduleCalls := range messagesByDir {
		content.WriteString(fmt.Sprintf("\n  // %s module notifications\n", module))

		for _, call := range moduleCalls {
			// Escape quotes in title and content
			escapedTitle := strings.ReplaceAll(call.Title, "'", "\\'")
			escapedContent := strings.ReplaceAll(call.Content, "'", "\\'")

			// Use just the title as the key
			key := call.Title

			// Check if key is already used, generate unique key if necessary
			uniqueKey := key
			counter := 1
			for usedKeys[uniqueKey] {
				uniqueKey = fmt.Sprintf("%s_%d", key, counter)
				counter++
			}

			usedKeys[uniqueKey] = true

			// Write record with both title and content as functions
			content.WriteString(fmt.Sprintf("  '%s': {\n", uniqueKey))
			content.WriteString(fmt.Sprintf("    title: () => $gettext('%s'),\n", escapedTitle))
			content.WriteString(fmt.Sprintf("    content: (args: any) => $gettext('%s', args),\n", escapedContent))
			content.WriteString("  },\n")
		}
	}

	content.WriteString("}\n\n")
	content.WriteString("export default notifications\n")

	// Write file
	err = os.WriteFile(tsFilePath, []byte(content.String()), 0644)
	if err != nil {
		logger.Errorf("Error writing TS file %s: %v\n", tsFilePath, err)
		return
	}

	logger.Infof("Generated single TS file: %s with %d notifications\n", tsFilePath, len(calls))
}
