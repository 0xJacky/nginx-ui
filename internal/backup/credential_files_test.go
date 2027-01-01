package backup

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

func TestCustomDirectoryBackupOmitsCredentials(t *testing.T) {
	root := t.TempDir()
	useInstallation(t, root, exporterAppINI, "exporter-crypto-secret")
	writeCredentialDatabase(t)
	crypto, cluster := settings.CryptoSettings.Secret, settings.ClusterSettings.Node
	t.Cleanup(func() { settings.CryptoSettings.Secret, settings.ClusterSettings.Node = crypto, cluster })
	settings.ClusterSettings.Node = []string{"http://192.0.2.1?name=one&node_secret=child%2Fsecret"}
	jwt, node, granted := cosysettings.AppSettings.JwtSecret, settings.NodeSettings.Secret, settings.BackupSettings.GrantedAccessPath
	t.Cleanup(func() {
		cosysettings.AppSettings.JwtSecret, settings.NodeSettings.Secret, settings.BackupSettings.GrantedAccessPath = jwt, node, granted
	})
	cosysettings.AppSettings.JwtSecret, settings.NodeSettings.Secret = "exporter-jwt-secret", "exporter-node-secret"
	settings.NginxSettings.HostPrivateKeyPath = filepath.Join(root, "host_key")
	storage := filepath.Join(t.TempDir(), "storage")
	settings.BackupSettings.GrantedAccessPath = []string{root, filepath.Dir(storage)}

	full, err := Backup()
	require.NoError(t, err)
	settings.CryptoSettings.Secret = "pin"
	held := []string{"app.ini", "copy/app.ini.bak", "copy/linked.ini", "env", "host_key", "backups/daily_1.zip.key",
		"backups/renamed.txt", "backups/custom_dir_etc_1.zip", "encoded.txt", "short.ini"}
	kept := []string{"database.db", "notes.txt", "backups/daily_1.zip", "nginx/nginx.conf", "site.key", "short.txt", "nginx-ui-backup-20261201/notes.txt"}
	for name, content := range map[string]string{
		"copy/app.ini.bak":                   exporterAppINI,
		"env":                                "A=1\x00NGINX_UI_NODE_SECRET=exporter-node-secret\x00",
		"host_key":                           "synthetic host key",
		"backups/daily_1.zip":                string(full.BackupContent),
		"backups/daily_1.zip.key":            full.AESKey + ":" + full.AESIv,
		"backups/renamed.txt":                full.AESKey + ":" + full.AESIv + "\n",
		"backups/custom_dir_etc_1.zip":       "earlier archive",
		"notes.txt":                          "host:port",
		"short.txt":                          "pin",
		"short.ini":                          "[crypto]\nSecret = pin\n",
		"encoded.txt":                        "http://192.0.2.1?node_secret=child%2Fsecret",
		"nginx-ui-backup-20261201/notes.txt": "notes",
		"nginx/nginx.conf":                   "events {}",
		"site.key":                           "synthetic site key",
	} {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	require.NoError(t, os.Link(cosysettings.ConfPath, filepath.Join(root, "copy/linked.ini")))

	for _, omit := range []bool{false, true} {
		result, err := createCustomDirectoryBackup(&model.AutoBackup{Name: "all", BackupType: model.BackupTypeCustomDir,
			StorageType: model.StorageTypeLocal, BackupPath: root, StoragePath: filepath.Dir(storage), OmitCredentials: omit})
		require.NoError(t, err)
		archive, err := zip.OpenReader(result.FilePath)
		require.NoError(t, err)
		var names []string
		for _, entry := range archive.File {
			names = append(names, entry.Name)
		}
		require.NoError(t, archive.Close())
		require.NoError(t, os.Remove(result.FilePath))
		require.Subset(t, names, kept)
		if omit {
			for _, name := range held {
				require.NotContains(t, names, name)
			}
		} else {
			require.Subset(t, names, held)
		}
	}
}

func TestStreamContainsAny(t *testing.T) {
	values := [][]byte{[]byte("short-value"), []byte("a-much-longer-value")}
	padding := strings.Repeat("x", 64<<10)
	for _, offset := range []int{0, 1, 5, 10, 18, 19, 20, 40} {
		for _, value := range values {
			content := padding[:len(padding)-64+offset] + string(value) + padding
			found, err := streamContainsAny(iotest.HalfReader(strings.NewReader(content)), values)
			require.NoError(t, err)
			require.True(t, found)
		}
	}
	found, err := streamContainsAny(bytes.NewReader([]byte(padding+"short-valu")), values)
	require.NoError(t, err)
	require.False(t, found)
	found, err = streamContainsAny(strings.NewReader("anything"), nil)
	require.NoError(t, err)
	require.False(t, found)
}

func TestInWorkDirectory(t *testing.T) {
	temporary := t.TempDir()
	t.Setenv("TMPDIR", temporary)
	t.Setenv("TMP", temporary)
	require.True(t, inWorkDirectory(filepath.Join(temporary, "nginx-ui-restore-123", "nginx-ui.zip")))
	require.True(t, inWorkDirectory(filepath.Join(temporary, "nginx-ui-backup-123", "nginx-ui", "app.ini")))
	require.False(t, inWorkDirectory(filepath.Join(temporary, "nginx-ui-backup-old", "notes.txt")))
	require.False(t, inWorkDirectory(filepath.Join(temporary, "sub", "nginx-ui-backup-123", "notes.txt")))
	require.False(t, inWorkDirectory(filepath.Join(filepath.Dir(temporary), "nginx-ui-backup-123", "notes.txt")))
}
