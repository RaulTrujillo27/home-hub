package assistant

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// The prompt comes from phase 0 (deploy/assistant-poc/prompt.md, round 2,
// Qwen3-4B-Instruct-2507). The system message is a fixed prefix, the same
// for every household and request, so llama.cpp reuses it from its cache;
// the household data and the text go after it, in the user message, and
// only those of the active household.
var (
	//go:embed prompt/system.txt
	systemPrompt string
	//go:embed prompt/user.txt
	userTemplate string
	//go:embed prompt/schema.json
	schemaJSON []byte
)

// responseFormat constrains the model to the schema (llama.cpp turns it into
// a grammar).
var responseFormat = mustResponseFormat()

// mustResponseFormat embeds the schema verbatim. llama.cpp's grammar keeps
// the properties in the order they are written, so the schema must not go
// through a Go map (which would sort them alphabetically and make the model
// decide on "people" before it has written the title).
func mustResponseFormat() json.RawMessage {
	if !json.Valid(schemaJSON) {
		panic("assistant: invalid embedded schema")
	}
	raw, err := json.Marshal(map[string]any{
		"type":        "json_schema",
		"json_schema": map[string]any{"name": "assistant_proposal", "strict": true, "schema": json.RawMessage(schemaJSON)},
	})
	if err != nil {
		panic("assistant: " + err.Error())
	}
	return raw
}

// SystemPrompt is the fixed prefix of every request.
func SystemPrompt() string { return strings.TrimRight(systemPrompt, "\n") }

// RenderUser is the user message: the household's people and lists and the
// text, marked as data.
func RenderUser(h Household, text string) string {
	var members []string
	for _, m := range h.Members {
		name, nick := cleanLine(m.Name), cleanLine(m.Nickname)
		switch {
		case name != "" && nick != "":
			members = append(members, "- "+name+" (apodos: "+nick+")")
		case name != "":
			members = append(members, "- "+name)
		case nick != "":
			members = append(members, "- "+nick)
		}
	}
	if len(members) == 0 {
		members = []string{"(nadie)"}
	}
	var lists []string
	for _, l := range h.Lists {
		line := "- " + cleanLine(l.Name)
		if l.IsDefault {
			line += " (predeterminada)"
		}
		lists = append(lists, line)
	}
	if len(lists) == 0 {
		lists = []string{"(ninguna)"}
	}
	// The text cannot close the data block.
	text = dataMarkers.Replace(text)
	return strings.NewReplacer(
		"{{MEMBERS}}", strings.Join(members, "\n"),
		"{{LISTS}}", strings.Join(lists, "\n"),
		"{{TEXT}}", text,
	).Replace(strings.TrimRight(userTemplate, "\n"))
}

// cleanLine keeps a household name on one line.
// dataMarkers neutralises the markers that delimit data in the user message.
var dataMarkers = strings.NewReplacer("<<<", "« «", ">>>", "» »")

// cleanLine collapses whitespace and neutralises data markers, so a name or
// list cannot break out of its line.
func cleanLine(s string) string {
	return dataMarkers.Replace(strings.Join(strings.Fields(s), " "))
}
