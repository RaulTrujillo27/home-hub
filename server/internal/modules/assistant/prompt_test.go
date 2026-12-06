package assistant

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The engine's grammar follows the schema's property order, so the schema
// must reach it exactly as written (a map round trip sorts the keys and the
// model then skips "people", which would come before "title").
func TestResponseFormatKeepsSchemaOrder(t *testing.T) {
	var rf struct {
		JSONSchema struct {
			Schema json.RawMessage `json:"schema"`
		} `json:"json_schema"`
	}
	if err := json.Unmarshal(responseFormat, &rf); err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Compact(&want, schemaJSON); err != nil {
		t.Fatal(err)
	}
	if got := string(rf.JSONSchema.Schema); got != want.String() {
		t.Fatalf("schema sent to the engine differs from prompt/schema.json:\n got %.200s\nwant %.200s", got, want.String())
	}
}
