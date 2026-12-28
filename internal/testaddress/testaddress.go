// Package testaddress builds addresses with passwords that are hard to tell from
// the rest of a URL, for tests that check that no answer shows them.
package testaddress

import (
	"errors"
	"net/url"
	"strings"
)

// Passwords returns passwords that hold mark next to every character that means
// something in a URL or in the text around one, and those that go with a token
// as the user name.
func Passwords(mark string) []string {
	passwords := []string{mark, "", "x-oauth-basic"}
	for _, piece := range []string{
		"#", "/", "?", "@", ":", "%", "%40", "%2F", "%zz", " ", "\t", "\n", "\x01", `\`, `"`, "'", "&", "=", ";",
		"[", "]", "//", "/@", "@/", "?a=", "://", "http://", "é",
	} {
		passwords = append(passwords, mark+piece+"x", "1"+piece+mark, "1"+piece+mark+piece+"2", piece+mark)
	}
	return passwords
}

// UserInfos returns the user information the password can be a part of.
func UserInfos(mark, password string) []string {
	if !strings.Contains(password, mark) {
		return []string{mark + ":" + password}
	}
	return []string{"user:" + password, "j.doe:" + password, "us@er:" + password, ":" + password, password}
}

// Starts returns what can stand in front of the user information.
func Starts() []string {
	return []string{
		"http://", "https://", "socks5://", "", "//", "http:/",
		"https://mirror.example/https://", "https://mirror.example:8443/https://", "https://mirror.example/",
	}
}

// Errors returns the errors net/url, net/http and lego write about an address.
func Errors(address string) []string {
	eof := errors.New("EOF")
	parsed, err := url.Parse(address)
	if err != nil {
		return []string{err.Error(), "get directory at '" + address + "': " + err.Error()}
	}
	texts := []string{"get directory at '" + address + "': EOF"}
	for _, shown := range []string{address, parsed.String(), parsed.Redacted()} {
		texts = append(texts, (&url.Error{Op: "Get", URL: shown, Err: eof}).Error())
	}
	return texts
}
