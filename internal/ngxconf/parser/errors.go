// Package parser implements a recursive-descent parser for Nginx and OpenResty
// configuration files, producing a lossless-capable ast.Config.
package parser

import (
	"errors"
	"fmt"
)

// Sentinel errors returned by the parser.
var (
	ErrUnexpectedToken      = errors.New("unexpected token")
	ErrUnexpectedEOF        = errors.New("unexpected end of file")
	ErrDisallowedDirective  = errors.New("disallowed directive")
	ErrIncludeCycle         = errors.New("include cycle detected")
	ErrMaxDepthExceeded     = errors.New("maximum block nesting depth exceeded")
	ErrIncludeLimitExceeded = errors.New("include limit exceeded")
)

// SyntaxError describes a syntax, validation, or include error with source
// location information.
type SyntaxError struct {
	Err     error
	Message string
	File    string
	Offset  int // 0-based byte offset
	Line    int // 1-based line number
	Column  int // 1-based byte column
}

// Error implements the error interface.
func (e *SyntaxError) Error() string {
	msg := e.Message
	if msg == "" && e.Err != nil {
		msg = e.Err.Error()
	}
	if e.File != "" {
		return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Column, msg)
	}
	return fmt.Sprintf("line %d, column %d (offset %d): %s", e.Line, e.Column, e.Offset, msg)
}

// Unwrap returns the underlying sentinel or wrapped error for errors.Is /
// errors.As.
func (e *SyntaxError) Unwrap() error {
	return e.Err
}
