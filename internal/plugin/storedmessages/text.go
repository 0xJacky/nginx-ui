package storedmessages

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/redact"
)

// Removed stands in for what a plugin said. The web interface translates it, see
// app/src/lib/helper/removedMessage.ts.
const Removed = "the message was removed during an update because it may contain a credential"

// pluginText matches what stands right in front of the text of a plugin. These
// are the wordings of the versions that stored the messages, so a change of an
// error in the code must not change them.
var pluginText = regexp.MustCompile(`plugin rpc error: ` +
	`|plugin handshake failed: ` +
	`|` + channelLost +
	`|(?:storage|deploy target|blocklist source|discovery provider) config field ` +
	`|^probe field ` +
	`|^probe plugin:\S+ failed: ` +
	// The issuance log quotes these two without the prefix of an error.
	`|msg="dns01: the plugin did not report its propagation timings".*? error=` +
	`|msg="dns01: the record has not propagated yet" detail=`)

// hostText matches what Nginx UI itself puts behind such a wording.
var hostText = regexp.MustCompile(`^(?:` + regexp.QuoteMeta(Removed) +
	// The template of an error whose parameters are stored next to it.
	`|\{0\}(?: is invalid: \{1\})?` +
	`|[A-Za-z_]+ is invalid: it is required` +
	`|context deadline exceeded|context canceled|jsonrpc: connection closed` +
	`|the gRPC channel of the plugin is down)$`)

const channelLost = "grpcbridge: transport unavailable: "

// channelText matches what Nginx UI puts behind channelLost. Behind another
// wording it is an address the plugin used.
var channelText = regexp.MustCompile(`^connecting to \S+(?: failed \([A-Z_]+\)|: context (?:deadline exceeded|canceled))$`)

// cleaner removes the texts of plugins from stored messages. A text that cannot
// be told apart from one of Nginx UI only loses the secrets.
type cleaner struct {
	secrets redact.Secrets
}

// text cleans one message. What a plugin said can hold anything, also line
// breaks, so it reaches to the end.
func (c cleaner) text(text string) string {
	for from := 0; from < len(text); {
		match := pluginText.FindStringIndex(text[from:])
		if match == nil {
			break
		}
		from += match[1]
		isHost := hostText.MatchString(text[from:]) ||
			strings.HasSuffix(text[:from], channelLost) && channelText.MatchString(text[from:])
		if !isHost {
			text = text[:from] + Removed
			break
		}
	}
	text = redact.CutPrivateKeys(text)
	if c.secrets.In(text) {
		text = c.secrets.Cut(text, Removed)
	}
	return text
}

// value cleans every text in a decoded JSON document.
func (c cleaner) value(node any) any {
	switch node := node.(type) {
	case string:
		if trimmed := strings.TrimSpace(node); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			// The answer of a node can be a document of its own.
			if cleaned, ok := c.document(node, c.value); ok {
				return cleaned
			}
		}
		return c.text(node)
	case []any:
		for i, child := range node {
			node[i] = c.value(child)
		}
	case map[string]any:
		// An error of Nginx UI is stored as a template and its parameters.
		template, _ := node["message"].(string)
		params, _ := node["params"].([]any)
		if len(params) > 0 && pluginText.MatchString(template) {
			for i := range params {
				params[i] = Removed
			}
		}
		for key, child := range node {
			node[key] = c.value(child)
		}
	}
	return node
}

// document cleans a JSON document with clean and returns it as it was when that
// changes nothing. It reports false for any other text.
func (c cleaner) document(text string, clean func(node any) any) (string, bool) {
	decoder := json.NewDecoder(strings.NewReader(text))
	// A large id must not lose digits.
	decoder.UseNumber()
	var node any
	if decoder.Decode(&node) != nil || decoder.More() {
		return text, false
	}
	before, err := json.Marshal(node)
	if err != nil {
		return text, false
	}
	after, err := json.Marshal(clean(node))
	if err != nil {
		return text, false
	}
	if bytes.Equal(before, after) {
		return text, true
	}
	return string(after), true
}

// json cleans every text of a JSON column.
func (c cleaner) json(text string) string {
	cleaned, ok := c.document(text, c.value)
	if !ok {
		return c.text(text)
	}
	return cleaned
}

// ddns cleans the DDNS configuration of a domain. Its other texts are no
// messages.
func (c cleaner) ddns(text string) string {
	cleaned, _ := c.document(text, func(node any) any {
		if config, ok := node.(map[string]any); ok {
			if message, ok := config["last_error"].(string); ok {
				config["last_error"] = c.text(message)
			}
		}
		return node
	})
	return cleaned
}

// ingressStatus cleans the conditions of an ingress, which repeat the error of
// its certificate.
func (c cleaner) ingressStatus(text string) string {
	cleaned, _ := c.document(text, func(node any) any {
		status, _ := node.(map[string]any)
		conditions, _ := status["conditions"].([]any)
		for _, condition := range conditions {
			if condition, ok := condition.(map[string]any); ok {
				if message, ok := condition["message"].(string); ok {
					condition["message"] = c.text(message)
				}
			}
		}
		return node
	})
	return cleaned
}

// logError matches the start of an error in the log of an issuance.
var logError = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \[Error\] `)

// log cleans the log of an issuance. It holds one JSON document per line, and
// errors that can have several lines.
func (c cleaner) log(log string) string {
	if !c.secrets.In(log) {
		// Looking for them in every line of a long log takes much longer.
		c.secrets = redact.Secrets{}
	}
	var entries []string
	for line := range strings.SplitSeq(log, "\n") {
		if len(entries) == 0 || logError.MatchString(line) || isLogDocument(line) {
			entries = append(entries, line)
			continue
		}
		entries[len(entries)-1] += "\n" + line
	}
	for i, entry := range entries {
		if isLogDocument(entry) {
			entries[i] = c.json(entry)
		} else {
			entries[i] = c.text(entry)
		}
	}
	return strings.Join(entries, "\n")
}

// isLogDocument reports whether a line is a message of the issuance and not a
// line of an error, which can quote the JSON answer of a service.
func isLogDocument(line string) bool {
	if !strings.HasPrefix(line, "{") {
		return false
	}
	var message struct {
		Message string `json:"message"`
	}
	return json.Unmarshal([]byte(line), &message) == nil &&
		slices.ContainsFunc([]string{"[Nginx UI]", "time="}, func(prefix string) bool {
			return strings.HasPrefix(message.Message, prefix)
		})
}
