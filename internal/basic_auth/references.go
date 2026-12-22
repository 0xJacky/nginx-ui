package basic_auth

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/uozi-tech/cosy/logger"
)

// Reference is one use of a managed password file in a site.
type Reference struct {
	Site       string `json:"site"`
	Server     int    `json:"server"`
	ServerName string `json:"server_name"`
	// Location is empty when the whole server is protected.
	Location string `json:"location,omitempty"`
	Slug     string `json:"slug"`
}

// ScanReferences returns every use of a managed password file in the sites,
// disabled ones included. Files that cannot be parsed are skipped.
func ScanReferences() []Reference {
	dir := nginx.GetConfPath("sites-available")
	entries, err := nginx.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			logger.Warnf("Scanning %s for password file references failed: %v", dir, err)
		}
		return nil
	}

	var refs []Reference
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		content, err := nginx.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		found, err := ReferencesIn(string(content))
		if err != nil {
			continue
		}
		for _, ref := range found {
			ref.Site = entry.Name()
			refs = append(refs, ref)
		}
	}
	return refs
}

// ReferencesIn returns every use of a managed password file in a
// configuration file, at any depth of its server blocks.
func ReferencesIn(content string) ([]Reference, error) {
	roots, err := parse(content)
	if err != nil {
		return nil, err
	}

	var refs []Reference
	for i, server := range textedit.ServerBlocks(roots) {
		name := serverName(server.Children)
		var walk func(children []*textedit.Statement, location string)
		walk = func(children []*textedit.Statement, location string) {
			for _, st := range children {
				if st.Name == directiveUserFile {
					if slug, ok := SlugFromPath(st.Arg(0)); ok {
						refs = append(refs, Reference{Server: i, ServerName: name, Location: location, Slug: slug})
					}
				}
				if st.HasBody() {
					inner := location
					if st.Name == "location" {
						inner = textedit.LocationPath(st)
					}
					walk(st.Children, inner)
				}
			}
		}
		walk(server.Children, "")
	}
	return refs, nil
}

// Slugs returns every managed password file a configuration file uses.
func Slugs(content string) []string {
	refs, err := ReferencesIn(content)
	if err != nil {
		return nil
	}
	var slugs []string
	for _, ref := range refs {
		if !slices.Contains(slugs, ref.Slug) {
			slugs = append(slugs, ref.Slug)
		}
	}
	return slugs
}

// FilterReferences keeps the references to one password file.
func FilterReferences(refs []Reference, slug string) []Reference {
	result := []Reference{}
	for _, ref := range refs {
		if ref.Slug == slug {
			result = append(result, ref)
		}
	}
	return result
}

func describeReferences(refs []Reference) string {
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		part := "site " + ref.Site
		if ref.Location != "" {
			part += " (location " + ref.Location + ")"
		}
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, ", ")
}
