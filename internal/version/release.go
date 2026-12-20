package version

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/transport"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
)

type ReleaseType string

const (
	ReleaseTypeStable     ReleaseType = "stable"
	ReleaseTypePrerelease ReleaseType = "prerelease"
	ReleaseTypeDev        ReleaseType = "dev"
)

type TReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadUrl string `json:"browser_download_url"`
	Size               uint   `json:"size"`
}

type TRelease struct {
	TagName     string          `json:"tag_name"`
	Name        string          `json:"name"`
	PublishedAt time.Time       `json:"published_at"`
	Body        string          `json:"body"`
	Prerelease  bool            `json:"prerelease"`
	Type        ReleaseType     `json:"type"`
	HTMLURL     string          `json:"html_url"`
	Assets      []TReleaseAsset `json:"assets"`
}

func (t *TRelease) GetAssetsMap() (m map[string]TReleaseAsset) {
	m = make(map[string]TReleaseAsset)
	for _, v := range t.Assets {
		m[v.Name] = v
	}
	return
}

func NewHTTPClient() (*http.Client, error) {
	if settings.HTTPSettings.HTTPProxy == "" {
		return http.DefaultClient, nil
	}

	clientTransport, err := transport.NewTransport(transport.WithProxy(settings.HTTPSettings.HTTPProxy))
	if err != nil {
		return nil, err
	}

	return &http.Client{Transport: clientTransport}, nil
}

func getLatestRelease() (data TRelease, err error) {
	client, err := NewHTTPClient()
	if err != nil {
		return
	}
	resp, err := client.Get(GetGithubLatestReleaseAPIUrl())
	if err != nil {
		err = fmt.Errorf("service.getLatestRelease http.Get err: %w", err)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		err = fmt.Errorf("service.getLatestRelease io.ReadAll err: %w", err)
		return
	}
	if resp.StatusCode != 200 {
		err = cosy.WrapErrorWithParams(ErrReleaseAPIFailed, string(body))
		return
	}
	err = json.Unmarshal(body, &data)
	if err != nil {
		err = fmt.Errorf("service.getLatestRelease json.Unmarshal err: %w", err)
		return
	}
	data.Type = ReleaseTypeStable
	return
}

func getLatestPrerelease() (data TRelease, err error) {
	client, err := NewHTTPClient()
	if err != nil {
		return
	}
	resp, err := client.Get(GetGithubReleasesListAPIUrl())
	if err != nil {
		err = fmt.Errorf("service.getLatestPrerelease http.Get err: %w", err)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		err = fmt.Errorf("service.getLatestPrerelease io.ReadAll err: %w", err)
		return
	}
	if resp.StatusCode != 200 {
		err = cosy.WrapErrorWithParams(ErrReleaseAPIFailed, string(body))
		return
	}

	var releaseList []TRelease

	err = json.Unmarshal(body, &releaseList)
	if err != nil {
		err = fmt.Errorf("service.getLatestPrerelease json.Unmarshal err: %w", err)
		return
	}

	latestDate := time.Time{}

	for _, release := range releaseList {
		if release.Prerelease && release.PublishedAt.After(latestDate) {
			data = release
			latestDate = release.PublishedAt
			data.Type = ReleaseTypePrerelease
		}
	}

	return
}

// ReleaseProvider overrides where release metadata comes from.
//
// The slot defaults to nil and only internal/demo fills it, so a production
// binary always asks GitHub. A demo instance cannot install an upgrade anyway,
// and should not be making outbound API calls on every visit to the About page.
type ReleaseProvider interface {
	// Release returns the release for a channel, or false to fall through to
	// the real lookup.
	Release(channel string) (TRelease, bool)
}

var releaseProvider ReleaseProvider

// SetReleaseProvider installs a release override. Call once, at boot.
func SetReleaseProvider(p ReleaseProvider) {
	releaseProvider = p
}

func GetRelease(channel string) (data TRelease, err error) {
	if p := releaseProvider; p != nil {
		if release, ok := p.Release(channel); ok {
			return release, nil
		}
	}

	stableRelease, err := getLatestRelease()
	if err != nil {
		return TRelease{}, err
	}

	switch ReleaseType(channel) {
	default:
		fallthrough
	case ReleaseTypeStable:
		return stableRelease, nil
	case ReleaseTypePrerelease:
		preRelease, err := getLatestPrerelease()
		if err != nil {
			return TRelease{}, err
		}
		// if preRelease is newer than stableRelease, return preRelease
		// otherwise return stableRelease
		if preRelease.PublishedAt.After(stableRelease.PublishedAt) {
			return preRelease, nil
		}
		return stableRelease, nil
	case ReleaseTypeDev:
		devRelease, err := getDevBuild()
		if err != nil {
			return TRelease{}, err
		}
		return devRelease, nil
	}
}
