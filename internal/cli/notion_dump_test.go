package cli

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestWriteNotionURLJSON(t *testing.T) {
	var out bytes.Buffer
	if err := writeNotionURL(&out, "https://notion.so/page", true); err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["notion_url"] != "https://notion.so/page" {
		t.Fatalf("output %s", out.String())
	}
}
