package npmimport

import (
	"context"
	"errors"
	"slices"

	"github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/model"
	dbquery "github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy"
)

var (
	e                    = cosy.NewErrorScope("npm_import")
	ErrNotNPMDatabase    = e.New(40001, "the file is not a readable Nginx Proxy Manager database: {0}")
	ErrUploadMissing     = e.New(40002, "upload the database.sqlite file of Nginx Proxy Manager: {0}")
	ErrPasswordFileTaken = e.New(40901, "the password file {0} already exists and does not hold the users of this access list")
)

// Result says what became of one item. Error is nil when it was imported.
type Result struct {
	ID    string      `json:"id"`
	Kind  string      `json:"kind"`
	Name  string      `json:"name"`
	Error *cosy.Error `json:"error,omitempty"`
}

func asCosyError(err error) *cosy.Error {
	if err == nil {
		return nil
	}
	if known, ok := errors.AsType[*cosy.Error](err); ok {
		return known
	}
	return &cosy.Error{Message: err.Error()}
}

func passwordFile(slug string) string { return basic_auth.DirectivePath(slug) }

func resolvePath(item *Item) (string, error) {
	if item.Kind == KindStream {
		return stream.ResolveAvailablePath(item.Name)
	}
	return site.ResolveAvailablePath(item.Name)
}

// MarkExisting flags the items whose name is taken, by a file here or by an
// earlier item of the list.
func MarkExisting(items []*Item) error {
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item.Problem != "" {
			continue
		}
		path, err := resolvePath(item)
		if err != nil {
			invalid(item)
			continue
		}
		exists, err := nginx.Exists(path)
		if err != nil {
			return err
		}
		if exists || seen[path] {
			item.Problem = ProblemExists
		}
		seen[path] = true
	}
	return nil
}

// Import writes the items with the given ids as disabled configurations. One
// that fails does not stop the others.
func Import(ctx context.Context, items []*Item, ids []string) []Result {
	results := make([]Result, 0, len(ids))
	for _, item := range items {
		if item.Problem == "" && slices.Contains(ids, item.ID) {
			results = append(results, Result{ID: item.ID, Kind: item.Kind, Name: item.Name, Error: asCosyError(write(ctx, item))})
		}
	}
	return results
}

func write(ctx context.Context, item *Item) error {
	if item.accessList != nil {
		if err := createPasswordFile(item.accessList); err != nil {
			return err
		}
	}
	if item.Kind == KindStream {
		return stream.Save(ctx, item.Name, item.Content, false, nil, "")
	}
	return site.Save(ctx, item.Name, item.Content, false, 0, nil, "")
}

// createPasswordFile stores the users of an access list. A file an earlier
// import created is used again when it has the same users.
func createPasswordFile(list *accessList) error {
	names := make([]string, 0, len(list.users))
	for _, user := range list.users {
		names = append(names, user.name)
	}
	slices.Sort(names)

	q := dbquery.BasicAuthFile
	known, err := q.Where(q.Slug.Eq(list.slug())).Count()
	if err != nil {
		return err
	}
	if known > 0 {
		users, _, err := basic_auth.Users(list.slug())
		if err != nil {
			return err
		}
		slices.Sort(users)
		if !slices.Equal(users, names) {
			return cosy.WrapErrorWithParams(ErrPasswordFileTaken, passwordFile(list.slug()))
		}
		return nil
	}

	file := &model.BasicAuthFile{Name: list.name, Slug: list.slug()}
	if err = basic_auth.Create(file); err != nil {
		return err
	}
	for _, user := range list.users {
		if _, err = basic_auth.AddUser(file.ID, user.name, user.password); err != nil {
			// A file with some of the users would lock the others out.
			if deleteErr := basic_auth.Delete(file.ID); deleteErr != nil {
				return deleteErr
			}
			return err
		}
	}
	return nil
}
