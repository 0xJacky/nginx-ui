package basic_auth

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy"
)

// fileMode lets the worker processes read the file. Nginx opens it on every
// request with the worker's user, not once as root like a certificate key.
const fileMode os.FileMode = 0o644

// usernamePattern keeps names safe in the file, in URLs and in the
// Authorization header, which cannot carry a colon in the name.
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@+-]{0,63}$`)

// All returns every managed password file.
func All() ([]*model.BasicAuthFile, error) {
	f := query.BasicAuthFile
	return f.Order(f.Name).Find()
}

// Get returns one managed password file.
func Get(id uint64) (*model.BasicAuthFile, error) {
	f := query.BasicAuthFile
	file, err := f.Where(f.ID.Eq(id)).First()
	if err != nil {
		return nil, ErrFileNotFound
	}
	return file, nil
}

// Users returns the user names of a password file. missing is set when the
// file is gone, in which case Nginx answers 403 to every request.
func Users(slug string) (users []string, missing bool, err error) {
	content, err := nginx.ReadFile(FilePath(slug))
	if os.IsNotExist(err) {
		return []string{}, true, nil
	}
	if err != nil {
		return nil, false, cosy.WrapErrorWithParams(ErrReadFile, err.Error())
	}
	return usersIn(string(content)), false, nil
}

func validateDetails(file *model.BasicAuthFile) error {
	file.Name = strings.TrimSpace(file.Name)
	if file.Name == "" || strings.ContainsAny(file.Name, "\r\n") {
		return ErrInvalidName
	}
	if file.HashFormat == "" {
		file.HashFormat = model.BasicAuthHashAuto
	}
	_, err := resolveHashFormat(file.HashFormat)
	return err
}

func validatePassword(password string) error {
	if password == "" || len(password) > maxPasswordLength || !utf8.ValidString(password) ||
		strings.ContainsFunc(password, unicode.IsControl) {
		return cosy.WrapErrorWithParams(ErrInvalidPassword, strconv.Itoa(maxPasswordLength))
	}
	return nil
}

// Create stores a new password file without users. Nginx rejects every
// login until one is added. A file that already exists at the path was not
// written by Nginx UI, so it is never taken over.
func Create(file *model.BasicAuthFile) error {
	if err := validateDetails(file); err != nil {
		return err
	}
	if !ValidSlug(file.Slug) {
		return ErrInvalidSlug
	}

	release := config.LockApply()
	defer release()

	f := query.BasicAuthFile
	count, err := f.Unscoped().Where(f.Slug.Eq(file.Slug)).Count()
	if err != nil {
		return err
	}
	if count > 0 {
		return cosy.WrapErrorWithParams(ErrSlugExists, file.Slug)
	}

	path := FilePath(file.Slug)
	exists, err := nginx.EntryExists(path)
	if err != nil {
		return cosy.WrapErrorWithParams(ErrReadFile, err.Error())
	}
	if exists {
		return cosy.WrapErrorWithParams(ErrFileExists, DirectivePath(file.Slug))
	}

	tx, err := write(file.Slug, "")
	if err != nil {
		return err
	}
	if err = model.UseDB().Create(file).Error; err != nil {
		return config.RollbackError(err, tx.Rollback)
	}
	return nil
}

// Update changes the name and the format of new password hashes. Stored
// hashes keep their format, since the passwords are not known.
func Update(id uint64, name, hashFormat string) (*model.BasicAuthFile, error) {
	file, err := Get(id)
	if err != nil {
		return nil, err
	}
	file.Name, file.HashFormat = name, hashFormat
	if err = validateDetails(file); err != nil {
		return nil, err
	}
	if err = model.UseDB().Model(file).Select("name", "hash_format").Updates(file).Error; err != nil {
		return nil, err
	}
	return file, nil
}

// AddUser adds a user that does not exist yet.
func AddUser(id uint64, username, password string) (*model.BasicAuthFile, error) {
	if !usernamePattern.MatchString(username) {
		return nil, ErrInvalidUsername
	}
	return setPassword(id, username, password, false)
}

// SetPassword changes the password of an existing user.
func SetPassword(id uint64, username, password string) (*model.BasicAuthFile, error) {
	return setPassword(id, username, password, true)
}

func setPassword(id uint64, username, password string, wantExisting bool) (*model.BasicAuthFile, error) {
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	return edit(id, func(file *model.BasicAuthFile, content string) (string, error) {
		exists := slices.Contains(usersIn(content), username)
		if exists && !wantExisting {
			return "", cosy.WrapErrorWithParams(ErrUserExists, username)
		}
		if !exists && wantExisting {
			return "", cosy.WrapErrorWithParams(ErrUserNotFound, username)
		}
		hash, err := hashPassword(password, file.HashFormat)
		if err != nil {
			return "", err
		}
		return withUser(content, username, hash), nil
	})
}

// DeleteUser removes a user from a password file.
func DeleteUser(id uint64, username string) (*model.BasicAuthFile, error) {
	return edit(id, func(_ *model.BasicAuthFile, content string) (string, error) {
		if !slices.Contains(usersIn(content), username) {
			return "", cosy.WrapErrorWithParams(ErrUserNotFound, username)
		}
		return withoutUser(content, username), nil
	})
}

// edit rewrites a password file. Nginx reads it on every request, so the
// change applies at once and neither a test nor a reload is needed.
func edit(id uint64, change func(file *model.BasicAuthFile, content string) (string, error)) (*model.BasicAuthFile, error) {
	release := config.LockApply()
	defer release()

	file, err := Get(id)
	if err != nil {
		return nil, err
	}
	content, err := nginx.ReadFile(FilePath(file.Slug))
	if err != nil && !os.IsNotExist(err) {
		return nil, cosy.WrapErrorWithParams(ErrReadFile, err.Error())
	}
	updated, err := change(file, string(content))
	if err != nil {
		return nil, err
	}
	tx, err := write(file.Slug, updated)
	if err != nil {
		return nil, err
	}
	// Record when the users changed last.
	if err = model.UseDB().Model(file).Select("updated_at").Updates(&model.BasicAuthFile{}).Error; err != nil {
		return nil, config.RollbackError(err, tx.Rollback)
	}
	return file, nil
}

func write(slug, content string) (*config.FileTransaction, error) {
	path := FilePath(slug)
	if err := nginx.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, cosy.WrapErrorWithParams(ErrWriteFile, err.Error())
	}
	tx := &config.FileTransaction{}
	if err := tx.Write(path, []byte(content), fileMode); err != nil {
		return nil, config.RollbackError(cosy.WrapErrorWithParams(ErrWriteFile, err.Error()), tx.Rollback)
	}
	return tx, nil
}

// Delete removes a password file that no configuration file uses.
func Delete(id uint64) error {
	release := config.LockApply()
	defer release()

	file, err := Get(id)
	if err != nil {
		return err
	}
	usage := ScanUsage()
	if refs := FilterReferences(usage.References, file.Slug); len(refs) > 0 {
		return cosy.WrapErrorWithParams(ErrFileInUse, describeReferences(refs))
	}
	// A file that cannot be read may use the password file.
	if err = usage.Err(); err != nil {
		return cosy.WrapErrorWithParams(ErrScanUsage, err.Error())
	}

	path := FilePath(file.Slug)
	snapshot, err := config.CaptureFile(path)
	if err != nil {
		return cosy.WrapErrorWithParams(ErrReadFile, err.Error())
	}
	if err = nginx.Remove(path); err != nil && !os.IsNotExist(err) {
		return cosy.WrapErrorWithParams(ErrWriteFile, err.Error())
	}
	if err = model.UseDB().Unscoped().Delete(&model.BasicAuthFile{}, id).Error; err != nil {
		return config.RollbackError(err, func() error { return snapshot.Restore(path) })
	}
	return nil
}

// SlugsExist reports the first slug that has no managed password file.
func SlugsExist(slugs []string) error {
	for _, slug := range slugs {
		f := query.BasicAuthFile
		count, err := f.Where(f.Slug.Eq(slug)).Count()
		if err != nil {
			return err
		}
		if count == 0 {
			return cosy.WrapErrorWithParams(ErrUnknownFile, slug)
		}
	}
	return nil
}

// ReadFiles returns the content of the given password files, keyed by their
// path relative to the Nginx configuration directory. It is meant for the
// synchronization to other nodes only. Missing files are left out. A file that
// cannot be read is left out too and reported in the error.
//
// It must not be called while the apply lock is held. It takes the lock so that
// it never sees a file that is half written.
func ReadFiles(slugs []string) (map[string]string, error) {
	release := config.LockApply()
	defer release()

	files := make(map[string]string, len(slugs))
	var failures []error
	for _, slug := range slugs {
		if !ValidSlug(slug) {
			continue
		}
		content, err := nginx.ReadFile(FilePath(slug))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			failures = append(failures, cosy.WrapErrorWithParams(ErrReadFile, err.Error()))
			continue
		}
		files[DirectivePath(slug)] = string(content)
	}
	return files, errors.Join(failures...)
}

// IsDeleted reports whether a password file was deleted, as opposed to one that
// is only missing from the disk.
func IsDeleted(slug string) (bool, error) {
	release := config.LockApply()
	defer release()

	exists, err := nginx.EntryExists(FilePath(slug))
	if err != nil || exists {
		return false, err
	}
	f := query.BasicAuthFile
	count, err := f.Where(f.Slug.Eq(slug)).Count()
	return err == nil && count == 0, err
}
