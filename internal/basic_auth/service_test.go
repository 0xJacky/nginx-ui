package basic_auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setup(t *testing.T) string {
	t.Helper()
	dir := useConfDir(t)
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.BasicAuthFile{}))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })
	return dir
}

func create(t *testing.T, slug string) *model.BasicAuthFile {
	t.Helper()
	file := &model.BasicAuthFile{Name: "Staff", Slug: slug, HashFormat: model.BasicAuthHashAPR1}
	require.NoError(t, Create(file))
	return file
}

func content(t *testing.T, slug string) string {
	t.Helper()
	raw, err := os.ReadFile(FilePath(slug))
	require.NoError(t, err)
	return string(raw)
}

func TestUserLifecycle(t *testing.T) {
	setup(t)
	file := create(t, "staff")
	assert.Empty(t, content(t, "staff"))

	_, err := AddUser(file.ID, "alice", "first: password")
	require.NoError(t, err)
	_, err = AddUser(file.ID, "bob", "other")
	require.NoError(t, err)

	users, missing, err := Users("staff")
	require.NoError(t, err)
	assert.False(t, missing)
	assert.Equal(t, []string{"alice", "bob"}, users)

	// The stored hash verifies with the salt it carries.
	hash := strings.TrimPrefix(strings.Split(content(t, "staff"), "\n")[0], "alice:")
	assert.Equal(t, hash, apr1Crypt([]byte("first: password"), []byte(strings.Split(hash, "$")[2])))

	_, err = SetPassword(file.ID, "alice", "second")
	require.NoError(t, err)
	assert.NotContains(t, content(t, "staff"), hash)
	assert.NotContains(t, content(t, "staff"), "second")

	_, err = AddUser(file.ID, "alice", "again")
	assertErrCode(t, err, ErrUserExists)
	_, err = SetPassword(file.ID, "carol", "x")
	assertErrCode(t, err, ErrUserNotFound)

	_, err = DeleteUser(file.ID, "alice")
	require.NoError(t, err)
	_, err = DeleteUser(file.ID, "alice")
	assertErrCode(t, err, ErrUserNotFound)
	users, _, err = Users("staff")
	require.NoError(t, err)
	assert.Equal(t, []string{"bob"}, users)
}

func TestInvalidUsersAreRejected(t *testing.T) {
	setup(t)
	file := create(t, "staff")
	for _, name := range []string{"", "a:b", "#a", "a b", "a\nb:x", "..", "a/b", strings.Repeat("a", 65)} {
		_, err := AddUser(file.ID, name, "x")
		assertErrCode(t, err, ErrInvalidUsername)
	}
	for _, password := range []string{"", "a\nb", "a\x00", "\xff", strings.Repeat("a", 129)} {
		_, err := AddUser(file.ID, "alice", password)
		assertErrCode(t, err, ErrInvalidPassword)
	}
	assert.Empty(t, content(t, "staff"))
}

func TestCreateNeverTakesOverAnExistingFile(t *testing.T) {
	setup(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(FilePath("mine")), 0o755))
	require.NoError(t, os.WriteFile(FilePath("mine"), []byte("me:hash\n"), 0o600))

	assertErrCode(t, Create(&model.BasicAuthFile{Name: "Mine", Slug: "mine"}), ErrFileExists)
	assert.Equal(t, "me:hash\n", content(t, "mine"))

	create(t, "staff")
	assertErrCode(t, Create(&model.BasicAuthFile{Name: "Again", Slug: "staff"}), ErrSlugExists)
}

func TestEditsKeepOtherLines(t *testing.T) {
	setup(t)
	file := create(t, "staff")
	require.NoError(t, os.WriteFile(FilePath("staff"), []byte("# team\nbob:{PLAIN}x:on call\r\nalice:h\nbob:stale"), 0o644))

	_, err := SetPassword(file.ID, "bob", "new")
	require.NoError(t, err)
	lines := strings.Split(content(t, "staff"), "\n")
	require.Len(t, lines, 4)
	assert.Equal(t, "# team", lines[0])
	assert.True(t, strings.HasPrefix(lines[1], "bob:$apr1$"))
	assert.True(t, strings.HasSuffix(lines[1], ":on call"))
	assert.Equal(t, "alice:h", lines[2])
}

func TestDeleteRefusesAFileInUse(t *testing.T) {
	dir := setup(t)
	file := create(t, "staff")
	sites := filepath.Join(dir, "sites-available")
	require.NoError(t, os.MkdirAll(sites, 0o755))
	site := filepath.Join(sites, "app")
	require.NoError(t, os.WriteFile(site, []byte("server { location /a { location /a/b { auth_basic x; auth_basic_user_file "+FilePath("staff")+"; } } }"), 0o644))

	refs := ScanUsage().References
	require.Len(t, refs, 1)
	assert.Equal(t, Reference{File: "sites-available/app", Site: "app", Location: "/a/b", Slug: "staff"}, refs[0])
	assertErrCode(t, Delete(file.ID), ErrFileInUse)
	assert.FileExists(t, FilePath("staff"))

	require.NoError(t, os.Remove(site))
	require.NoError(t, Delete(file.ID))
	assert.NoFileExists(t, FilePath("staff"))
	_, err := Get(file.ID)
	assertErrCode(t, err, ErrFileNotFound)

	// The identifier can be used again.
	create(t, "staff")
}

func TestUpdateKeepsTheSlug(t *testing.T) {
	setup(t)
	file := create(t, "staff")
	updated, err := Update(file.ID, " Team ", model.BasicAuthHashAuto)
	require.NoError(t, err)
	assert.Equal(t, "Team", updated.Name)

	stored, err := Get(file.ID)
	require.NoError(t, err)
	assert.Equal(t, "staff", stored.Slug)
	assert.Equal(t, model.BasicAuthHashAuto, stored.HashFormat)

	_, err = Update(file.ID, "Team", "bcrypt")
	assertErrCode(t, err, ErrHashFormatUnsupported)
}

func TestMissingFileIsReported(t *testing.T) {
	setup(t)
	file := create(t, "staff")
	require.NoError(t, os.Remove(FilePath("staff")))
	_, missing, err := Users("staff")
	require.NoError(t, err)
	assert.True(t, missing)

	// Adding a user brings the file back.
	_, err = AddUser(file.ID, "alice", "x")
	require.NoError(t, err)
	assert.FileExists(t, FilePath("staff"))
}

func TestManagedFilesCountAsSecrets(t *testing.T) {
	useConfDir(t)
	assert.True(t, config.IsSecretFileContent(FilePath("staff"), nil))
	assert.NoError(t, config.ValidateConfigFilename(FilePath("staff")), "the cluster sync can write the file on a node")
}
