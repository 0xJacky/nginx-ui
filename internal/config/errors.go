package config

import "github.com/uozi-tech/cosy"

var (
	e                               = cosy.NewErrorScope("config")
	ErrConfigFilenameNotAllowed     = e.New(40014, "file name is not allowed: {0}")
	ErrConfigContentMustBeUTF8Text  = e.New(40015, "file content must be valid UTF-8 text")
	ErrConfigContentHasControlChars = e.New(40016, "file content contains invalid control characters")
	ErrConfigDirectiveNotAllowed    = e.New(40017, "file content contains restricted nginx directive: {0}")
	ErrConfigDataInvalid            = e.New(40018, "file content must be valid PEM or htpasswd data")
	ErrSecretFileHiddenFromReadOnly = e.New(40019, "secret files are hidden from read-only service tokens")
	ErrConfigIncludeGlobUnsupported = e.New(40020, "include pattern uses glob syntax that cannot be validated: {0}")
	ErrIncludedDirectiveNotAllowed  = e.New(40021, "included file {0} contains restricted nginx directive: {1}")
	// ErrConfigRestrictedDirectiveConfirmRequired asks an interactive
	// administrator to confirm a save with restricted directives. The request
	// repeats with allow_restricted_directives set to apply it. Besides {0} and
	// {1}, this error and the next one carry the []RestrictedStatement as JSON.
	ErrConfigRestrictedDirectiveConfirmRequired = e.New(40022, "restricted nginx directives need confirmation: {0} in {1}")
	// ErrConfigRestrictedDirectiveNeedsTwoFactor is returned when the account
	// has no second factor to step up with, so there is nothing to confirm.
	ErrConfigRestrictedDirectiveNeedsTwoFactor = e.New(40023, "saving restricted nginx directives requires two-factor authentication on your account: {0} in {1}")
	ErrPathIsNotUnderTheNginxConfDir           = e.New(50006, "path: {0} is not under the nginx conf dir: {1}")
	ErrDstFileExists                           = e.New(50007, "destination file: {0} already exists")
	ErrNginxTestFailed                         = e.New(50008, "nginx test failed: {0}")
	ErrNginxReloadFailed                       = e.New(50009, "nginx reload failed: {0}")
	ErrCannotDeleteProtectedPath               = e.New(50010, "cannot delete protected path")
	ErrFileNotFound                            = e.New(50011, "file or directory not found: {0}")
	ErrDeletePathNotUnderNginxConfDir          = e.New(50012, "you are not allowed to delete a file outside of the nginx config path")
	ErrCannotDeleteNginxConfDir                = e.New(50013, "cannot delete the nginx config directory")
	// ErrPathInNginxModulesDir refuses a configuration write that resolves
	// into the nginx modules directory, whose files load_module trusts.
	ErrPathInNginxModulesDir = e.New(40024, "path is inside the nginx modules directory: {0}")
	// ErrPathHoldsNginxModulesDir refuses a configuration write to a
	// directory the nginx modules directory lies in: renaming it away would
	// let another directory take the modules directory's place.
	ErrPathHoldsNginxModulesDir = e.New(40025, "path contains the nginx modules directory: {0}")
	// ErrPathNotResolvedOnNginxTarget refuses a configuration write whose
	// path cannot be placed relative to the nginx modules directory: the
	// machine that runs nginx cannot be asked, or cannot resolve it.
	ErrPathNotResolvedOnNginxTarget = e.New(40026, "path could not be resolved on the nginx target: {0}")
	// ErrPathIsProcessRelative refuses a configuration write or an include
	// whose path lies in /proc, /sys or /dev, or resolves into one of them:
	// where it ends depends on the process that opens it.
	ErrPathIsProcessRelative = e.New(40027, "path leads through /proc, /sys or /dev: {0}")
	// ErrConfigIncludeNotRegularFile refuses an include matching a
	// directory, a FIFO, a device or anything else that is not a regular
	// file. Validation never reads it, since such a read can block or never
	// end, and nginx could not parse it either.
	ErrConfigIncludeNotRegularFile = e.New(40028, "included path is not a regular file: {0}")
	// ErrConfigIncludeLimitExceeded refuses a configuration whose includes
	// go deeper, match more files or hold more bytes than validation reads.
	ErrConfigIncludeLimitExceeded = e.New(40029, "included files exceed the validation limits at: {0}")
	// ErrConfigWritePathNotAllowed refuses a statement that makes nginx
	// create or write a file outside its log and temp directories. The
	// master process opens such files as root, so only a request that passed
	// the two-factor step-up may place them anywhere else.
	ErrConfigWritePathNotAllowed = e.New(40030, "nginx directive {0} writes outside the nginx log and temp directories: {1}")
	// The following errors refuse a statement for the path or address it
	// names, not for its directive, and say so. A path that cannot be
	// resolved is refused with them as well. They name the path only for the
	// file being written. The caller sent its content, or Nginx UI derived it
	// from the configuration on disk for a caller that may change it, such as
	// the inherited log that inspection copies into a site.

	// ErrConfigLogPathProtected refuses a log below a directory Nginx reads
	// configuration or modules from.
	ErrConfigLogPathProtected = e.New(40031, "the log path of {0} is in a protected location or cannot be checked: {1}. Use an absolute path in the Nginx log directory, usually /var/log/nginx/")
	// ErrConfigWritePathProtected is ErrConfigLogPathProtected for the other
	// files and directories Nginx writes, such as a cache.
	ErrConfigWritePathProtected = e.New(40032, "the path of {0} is in a protected location or cannot be checked: {1}. Use an absolute path in an Nginx log, cache or temp directory")
	// ErrConfigIncludePathNotTrusted refuses an include that can read files
	// outside the configuration directory and the trusted system directories.
	ErrConfigIncludePathNotTrusted = e.New(40033, "the path of {0} is outside the trusted directories or cannot be checked: {1}. Use a path in the Nginx configuration directory")
	// ErrConfigModulePathNotTrusted refuses a load_module of a file that is
	// not installed in the modules directory.
	ErrConfigModulePathNotTrusted = e.New(40034, "{0} does not name an installed Nginx module, or its path cannot be checked: {1}. Use a module in the Nginx modules directory")
	// ErrConfigContainerSocketNotAllowed refuses an upstream address that is
	// a container runtime's control socket.
	ErrConfigContainerSocketNotAllowed = e.New(40035, "{0} connects to the control socket of a container runtime, which gives control over the server")
	// ErrIncludedLogPathNotAllowed and ErrIncludedPathNotAllowed are the
	// errors above, and ErrConfigWritePathNotAllowed, for a statement of an
	// included file. They leave out the path, which the caller may not be
	// able to read.
	ErrIncludedLogPathNotAllowed = e.New(40036, "the log path of {1} in the included file {0} is not allowed. Use an absolute path in the Nginx log directory, usually /var/log/nginx/")
	ErrIncludedPathNotAllowed    = e.New(40037, "the path or address of {1} in the included file {0} is not allowed. Change it in that file")
	// ErrCopiedLogNotAllowed refuses an action of Nginx UI on a file into
	// which traffic inspection copied a restricted log of nginx.conf, when it
	// is not certain that nginx.conf still has that log.
	ErrCopiedLogNotAllowed = e.New(40038, "Traffic Inspection copied the log {0} from nginx.conf into this file, and Nginx UI cannot confirm that nginx.conf still uses it. Turn Traffic Inspection off for this site or stream, then try again")
	// ErrConfigDataDirServeNotAllowed refuses a root or alias directive saved
	// by a service token that can serve the Nginx UI data directory.
	ErrConfigDataDirServeNotAllowed = e.New(40039, "nginx directive {0} cannot serve the Nginx UI data directory: {1}")
	// ErrDataFileHiddenFromServiceToken refuses a service token read of a
	// file that belongs to Nginx UI's own data or holds its credentials.
	ErrDataFileHiddenFromServiceToken = e.New(40040, "Nginx UI data files are hidden from service tokens")
)
