package basic_auth

import "github.com/uozi-tech/cosy"

var (
	e                        = cosy.NewErrorScope("basic_auth")
	ErrInvalidName           = e.New(40001, "password file name is required and must be a single line")
	ErrInvalidSlug           = e.New(40002, "identifier must use lowercase letters, digits and hyphens, and start with a letter or digit")
	ErrSlugExists            = e.New(40003, "identifier {0} is already used by another password file")
	ErrFileExists            = e.New(40004, "{0} already exists and was not created by Nginx UI; choose another identifier")
	ErrHashFormatUnsupported = e.New(40005, "this hash format is not supported by the Nginx on this system")
	ErrInvalidUsername       = e.New(40006, "username must use letters, digits and . _ @ + -, start with a letter or digit, and have at most 64 characters")
	ErrInvalidPassword       = e.New(40007, "password must have 1 to {0} bytes and no control characters")
	ErrUserExists            = e.New(40008, "user {0} already exists in this password file")
	ErrFileInUse             = e.New(40009, "password file is still used by {0}")
	ErrUnknownFile           = e.New(40010, "password file {0} does not exist")
	ErrConfigSyntax          = e.New(40011, "the configuration could not be parsed")
	ErrServerNotFound        = e.New(40012, "server block {0} not found")
	ErrLocationNotFound      = e.New(40013, "location {0} not found in server block {1}")
	ErrManualRules           = e.New(40014, "{0} contains auth_basic directives that were not written by Nginx UI; remove them first")
	ErrInvalidMode           = e.New(40015, "unknown basic auth mode {0}")
	ErrFileNotFound          = e.New(40401, "password file not found")
	ErrUserNotFound          = e.New(40402, "user {0} does not exist in this password file")
	ErrReadFile              = e.New(50001, "failed to read password file: {0}")
	ErrWriteFile             = e.New(50002, "failed to write password file: {0}")
	ErrScanUsage             = e.New(50003, "could not check where the password file is used: {0}")
)
