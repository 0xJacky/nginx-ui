package self_check

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

// CheckNginxConfIncludeSites checks if nginx.conf include sites-enabled
func CheckNginxConfIncludeSites() error {
	path := nginx.GetConfEntryPath()

	content, err := os.ReadFile(path)
	if err != nil {
		return ErrFailedToReadNginxConf
	}

	// parse nginx.conf
	c, err := parser.ParseBytes(content, parser.Options{FilePath: path})
	if err != nil {
		return ErrParseNginxConf
	}

	// find http block
	for _, v := range c.Block.Directives {
		if v.Name == "http" && v.Block != nil {
			// find include sites-enabled
			for _, directive := range v.Block.Directives {
				if directive.Name == "include" && len(directive.Parameters) > 0 &&
					strings.Contains(directive.Parameters[0].Value, "sites-enabled/*") {
					return nil
				}
			}
			return ErrNginxConfNotIncludeSitesEnabled
		}
	}

	return ErrNginxConfNoHttpBlock
}

// CheckNginxConfIncludeStreams checks if nginx.conf include streams-enabled
func CheckNginxConfIncludeStreams() error {
	path := nginx.GetConfEntryPath()

	content, err := os.ReadFile(path)
	if err != nil {
		return ErrFailedToReadNginxConf
	}

	// parse nginx.conf
	c, err := parser.ParseBytes(content, parser.Options{FilePath: path})
	if err != nil {
		return ErrParseNginxConf
	}

	// find stream block
	for _, v := range c.Block.Directives {
		if v.Name == "stream" && v.Block != nil {
			// find include streams-enabled
			for _, directive := range v.Block.Directives {
				if directive.Name == "include" && len(directive.Parameters) > 0 &&
					strings.Contains(directive.Parameters[0].Value, "streams-enabled/*") {
					return nil
				}
			}
			return ErrNginxConfNotIncludeStreamEnabled
		}
	}

	return ErrNginxConfNoStreamBlock
}

// FixNginxConfIncludeSites attempts to fix nginx.conf include sites-enabled
func FixNginxConfIncludeSites() error {
	path := nginx.GetConfEntryPath()

	content, err := os.ReadFile(path)
	if err != nil {
		return ErrFailedToReadNginxConf
	}

	// parse nginx.conf
	c, err := parser.ParseBytes(content, parser.Options{FilePath: path})
	if err != nil {
		return ErrParseNginxConf
	}

	// find http block
	for _, v := range c.Block.Directives {
		if v.Name == "http" && v.Block != nil {
			// check if sites-enabled/* include already exists
			for _, directive := range v.Block.Directives {
				if directive.Name == "include" && len(directive.Parameters) > 0 &&
					strings.Contains(directive.Parameters[0].Value, "sites-enabled/*") {
					// already exists, nothing to do
					return nil
				}
			}

			// create a backup file (+.bak.timestamp)
			backupPath := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
			err = os.WriteFile(backupPath, content, 0644)
			if err != nil {
				return ErrFailedToCreateBackup
			}

			// add include sites-enabled/* to http block
			v.Block.AddDirective(ast.NewDirective("include", resolvePath("sites-enabled/*")))

			// write to file
			return os.WriteFile(path, []byte(dumper.DumpBlock(c.Block, dumper.IndentedStyle)), 0644)
		}
	}

	// if no http block, append http block with include sites-enabled/*
	// create a backup file (+.bak.timestamp) before modifying
	backupPath := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
	err = os.WriteFile(backupPath, content, 0644)
	if err != nil {
		return ErrFailedToCreateBackup
	}

	content = append(content, fmt.Appendf(nil, "\nhttp {\n\tinclude %s;\n}\n", resolvePath("sites-enabled/*"))...)
	return os.WriteFile(path, content, 0644)
}

// FixNginxConfIncludeStreams attempts to fix nginx.conf include streams-enabled
func FixNginxConfIncludeStreams() error {
	path := nginx.GetConfEntryPath()

	content, err := os.ReadFile(path)
	if err != nil {
		return ErrFailedToReadNginxConf
	}

	// parse nginx.conf
	c, err := parser.ParseBytes(content, parser.Options{FilePath: path})
	if err != nil {
		return ErrParseNginxConf
	}

	// find stream block
	for _, v := range c.Block.Directives {
		if v.Name == "stream" && v.Block != nil {
			// check if streams-enabled/* include already exists
			for _, directive := range v.Block.Directives {
				if directive.Name == "include" && len(directive.Parameters) > 0 &&
					strings.Contains(directive.Parameters[0].Value, "streams-enabled/*") {
					// already exists, nothing to do
					return nil
				}
			}

			// create a backup file (+.bak.timestamp)
			backupPath := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
			err = os.WriteFile(backupPath, content, 0644)
			if err != nil {
				return ErrFailedToCreateBackup
			}

			// add include streams-enabled/* to stream block
			v.Block.AddDirective(ast.NewDirective("include", resolvePath("streams-enabled/*")))

			// write to file
			return os.WriteFile(path, []byte(dumper.DumpBlock(c.Block, dumper.IndentedStyle)), 0644)
		}
	}

	// if no stream block, append stream block with include streams-enabled/*
	// create a backup file (+.bak.timestamp) before modifying
	backupPath := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
	err = os.WriteFile(backupPath, content, 0644)
	if err != nil {
		return ErrFailedToCreateBackup
	}

	content = append(content, fmt.Appendf(nil, "\nstream {\n\tinclude %s;\n}\n", resolvePath("streams-enabled/*"))...)
	return os.WriteFile(path, content, 0644)
}

// CheckNginxConfIncludeConfD checks if nginx.conf includes conf.d directory
func CheckNginxConfIncludeConfD() error {
	path := nginx.GetConfEntryPath()

	content, err := os.ReadFile(path)
	if err != nil {
		return ErrFailedToReadNginxConf
	}

	// parse nginx.conf
	c, err := parser.ParseBytes(content, parser.Options{FilePath: path})
	if err != nil {
		return ErrParseNginxConf
	}

	// find http block
	for _, v := range c.Block.Directives {
		if v.Name == "http" && v.Block != nil {
			// find include conf.d
			for _, directive := range v.Block.Directives {
				if directive.Name == "include" && len(directive.Parameters) > 0 &&
					strings.Contains(directive.Parameters[0].Value, "conf.d/*") {
					return nil
				}
			}
			return ErrNginxConfNotIncludeConfD
		}
	}

	return ErrNginxConfNoHttpBlock
}

// FixNginxConfIncludeConfD attempts to fix nginx.conf to include conf.d directory
func FixNginxConfIncludeConfD() error {
	path := nginx.GetConfEntryPath()

	content, err := os.ReadFile(path)
	if err != nil {
		return ErrFailedToReadNginxConf
	}

	// parse nginx.conf
	c, err := parser.ParseBytes(content, parser.Options{FilePath: path})
	if err != nil {
		return ErrParseNginxConf
	}

	// find http block
	for _, v := range c.Block.Directives {
		if v.Name == "http" && v.Block != nil {
			// check if conf.d/* include already exists
			for _, directive := range v.Block.Directives {
				if directive.Name == "include" && len(directive.Parameters) > 0 &&
					strings.Contains(directive.Parameters[0].Value, "conf.d/*") {
					// already exists, nothing to do
					return nil
				}
			}

			// create a backup file (+.bak.timestamp)
			backupPath := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
			err = os.WriteFile(backupPath, content, 0644)
			if err != nil {
				return ErrFailedToCreateBackup
			}

			// add include conf.d/* to http block
			v.Block.AddDirective(ast.NewDirective("include", resolvePath("conf.d/*")))

			// write to file
			return os.WriteFile(path, []byte(dumper.DumpBlock(c.Block, dumper.IndentedStyle)), 0644)
		}
	}

	// if no http block, append http block with include conf.d/*
	// create a backup file (+.bak.timestamp) before modifying
	backupPath := fmt.Sprintf("%s.bak.%d", path, time.Now().Unix())
	err = os.WriteFile(backupPath, content, 0644)
	if err != nil {
		return ErrFailedToCreateBackup
	}

	content = append(content, fmt.Appendf(nil, "\nhttp {\n\tinclude %s;\n}\n", resolvePath("conf.d/*"))...)
	return os.WriteFile(path, content, 0644)
}
