package config

import "errors"

// ValidateDerivedConfigFile validates a configuration nginx-ui generated from
// another one, such as the maintenance configuration of a site, before it is
// written to path. It applies the rules of a save without the two-factor
// step-up, with one exception: a restricted statement that the source
// configuration at sourcePath, or a file it includes, holds as nginx reads it
// passes. The source was saved through the step-up, or predates it, and the
// generated file only carries such a statement over. Any other restricted
// statement is refused, so nothing nginx-ui writes into the generated file
// can add one.
//
// The generated file is held to the UTF-8 and control character check
// unless its source fails that check itself, since the file copies the
// source's comments and words; the files it includes are on disk already
// and are not checked for it.
//
// No step-up applies to a generated file, so a refusal is returned as the
// plain validation error rather than as a RestrictedDirectiveError.
func ValidateDerivedConfigFile(path string, content []byte, sourcePath string, sourceContent []byte) error {
	paths := &nginxPathPolicy{}
	existing := newSourceStatements()

	// The source is only read, never written, so its own path is not checked.
	paths.prefetchStatements(sourcePath, sourceContent, true)
	_ = validateConfigIncludes(sourcePath, sourceContent, validateOptions{
		allowRestricted: true,
		paths:           paths,
		record:          existing,
	})

	err := validateConfigFile(path, content, validateOptions{paths: paths, existing: existing})
	if restricted, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
		return restricted.err
	}
	return err
}

// recordSourceStatements records the restricted statements of one file of
// a source configuration. It goes on past every statement the rules refuse
// for another reason and past content the content check refuses, noting
// that, so a source nginx-ui could not save itself still has every
// restricted statement it holds recorded.
func recordSourceStatements(content []byte, opts validateOptions) {
	if ValidateDataContent(content) != nil {
		opts.record.rawContent = true
	}
	_ = visitConfigStatementsWithSource(content, func(statement []string, source statementSource) error {
		_ = validateConfigStatement(statement, opts.forStatement(strictStatementWalk, source))
		return nil
	})
	opts.paths.prefetchStatements("", content, false)
	_ = visitStatementsWithSource(content, true, func(statement []string, _ rune, source statementSource) error {
		_ = validateNginxPathStatement(statement, opts.forStatement(nginxStatementWalk, source), nil)
		return nil
	})
}
