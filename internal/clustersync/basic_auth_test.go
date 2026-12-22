package clustersync

import (
	"slices"
	"testing"
)

func TestPasswordFilesFollowTheSitesThatUseThem(t *testing.T) {
	withConfDir(t, map[string]string{
		"nginx-ui/auth/staff.htpasswd":  "alice:hash\n",
		"nginx-ui/auth/unused.htpasswd": "bob:hash\n",
		".htpasswd":                     "own:hash\n",
	})

	slugs := usedPasswordFiles([]ConfigFile{
		{Name: "a", Content: "server {\n    auth_basic x;\n    auth_basic_user_file nginx-ui/auth/staff.htpasswd;\n}\n"},
		{Name: "b", Content: "server {\n    auth_basic x;\n    auth_basic_user_file .htpasswd;\n    location / {\n        auth_basic_user_file nginx-ui/auth/gone.htpasswd;\n    }\n}\n"},
	})
	if !slices.Equal(slugs, []string{"gone", "staff"}) {
		t.Fatalf("used password files = %v", slugs)
	}

	pushItem, ok := passwordFileItem(slugs)
	if !ok || !pushItem.blocking || pushItem.name != "password files (1)" {
		t.Fatalf("expected one blocking item for the existing file, got %+v", pushItem)
	}
	if _, ok := passwordFileItem([]string{"gone"}); ok {
		t.Fatal("a missing file must not produce an item")
	}
}
