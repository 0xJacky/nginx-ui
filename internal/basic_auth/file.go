package basic_auth

import "strings"

// A password file has one "name:hash[:comment]" entry per line. Lines that
// start with # are comments. Edits keep every line they do not concern.

func entryUser(line string) (string, bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" || line[0] == '#' {
		return "", false
	}
	name, _, ok := strings.Cut(line, ":")
	return name, ok && name != ""
}

// usersIn returns the user names of a file in order, without duplicates.
func usersIn(content string) []string {
	users := []string{}
	seen := map[string]bool{}
	for line := range strings.Lines(content) {
		if name, ok := entryUser(strings.TrimSuffix(line, "\n")); ok && !seen[name] {
			seen[name] = true
			users = append(users, name)
		}
	}
	return users
}

// withUser sets the hash of a user, appending the user when it is new.
// Nginx uses the first entry of a name, so later duplicates are dropped.
func withUser(content, username, hash string) string {
	var b strings.Builder
	replaced := false
	for line := range strings.Lines(content) {
		text := strings.TrimRight(line, "\r\n")
		if name, ok := entryUser(text); ok && name == username {
			if replaced {
				continue
			}
			replaced = true
			text = username + ":" + hash + entryComment(text)
		}
		b.WriteString(text + "\n")
	}
	if !replaced {
		b.WriteString(username + ":" + hash + "\n")
	}
	return b.String()
}

func withoutUser(content, username string) string {
	var b strings.Builder
	for line := range strings.Lines(content) {
		if name, ok := entryUser(strings.TrimRight(line, "\r\n")); ok && name == username {
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}

// entryComment returns the part of an entry behind its hash, with the colon.
func entryComment(line string) string {
	parts := strings.SplitN(line, ":", 3)
	if len(parts) < 3 {
		return ""
	}
	return ":" + parts[2]
}
