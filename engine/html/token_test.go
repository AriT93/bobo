package html

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"testing"
)

var escape = regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)

func unescape(s string) string {
	return escape.ReplaceAllStringFunc(s, func(code string) string {
		v, _ := strconv.ParseInt(code[2:], 16, 32)
		return string(rune(v))
	})
}

func TestTokenizerFixtures(t *testing.T) {
	dir := os.Getenv("BOBO_HTML5LIB_DIR")
	if dir == "" {
		t.Skip("BOBO_HTML5LIB_DIR unset")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "tokenizer", "*.test"))
	if len(paths) == 0 {
		paths, err = filepath.Glob(filepath.Join(dir, "*.test"))
	}
	if err != nil || len(paths) == 0 {
		t.Fatal("tokenizer fixtures missing", err)
	}
	states := map[string]State{"Data state": Data, "RCDATA state": RCDATA, "RAWTEXT state": RawText, "PLAINTEXT state": Plaintext, "Script data state": ScriptData, "CDATA section state": CDATA}
	total, failed := 0, 0
	for _, path := range paths {
		var suite struct {
			Tests []struct {
				Input, Description, LastStartTag string
				DoubleEscaped                    bool
				InitialStates                    []string
				Output                           [][]any
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, &suite); err != nil {
			t.Fatal(err)
		}
		for i, tc := range suite.Tests {
			if len(tc.InitialStates) == 0 {
				tc.InitialStates = []string{"Data state"}
			}
			if tc.DoubleEscaped {
				tc.Input = unescape(tc.Input)
				for _, row := range tc.Output {
					for j, v := range row {
						if s, ok := v.(string); ok {
							row[j] = unescape(s)
						}
					}
				}
			}
			for _, state := range tc.InitialStates {
				total++
				var z Tokenizer
				z.SetState(states[state], tc.LastStartTag)
				var bytewise Tokenizer
				bytewise.SetState(states[state], tc.LastStartTag)
				var streamed []Token
				for i := range len(tc.Input) {
					bytewise.Feed([]byte(tc.Input[i : i+1]))
					for tok, ok := bytewise.Next(); ok; tok, ok = bytewise.Next() {
						streamed = append(streamed, tok)
					}
				}
				bytewise.Finish()
				for tok, ok := bytewise.Next(); ok; tok, ok = bytewise.Next() {
					streamed = append(streamed, tok)
				}
				z.Feed([]byte(tc.Input))
				z.Finish()
				got := [][]any{}
				for {
					tok, ok := z.Next()
					if !ok || len(streamed) == 0 || !reflect.DeepEqual(tok, streamed[0]) {
						t.Fatalf("%s:%d %s %q chunk mismatch: %#v vs %#v", filepath.Base(path), i+1, state, tc.Input, tok, streamed)
					}
					streamed = streamed[1:]
					if tok.Type == ErrorToken {
						break
					}
					var row []any
					switch tok.Type {
					case TextToken:
						if len(got) > 0 && got[len(got)-1][0] == "Character" {
							prev := got[len(got)-1]
							prev[1] = prev[1].(string) + tok.Data
							continue
						}
						row = []any{"Character", tok.Data}
					case CommentToken:
						row = []any{"Comment", tok.Data}
					case ProcessingInstructionToken:
						row = []any{"ProcessingInstruction", tok.Target, tok.Data}
					case StartTagToken, SelfClosingTagToken:
						attrs := map[string]any{}
						for _, a := range tok.Attr {
							attrs[a.Key] = a.Val
						}
						row = []any{"StartTag", tok.Data, attrs}
						if tok.Type == SelfClosingTagToken {
							row = append(row, true)
						}
					case EndTagToken:
						row = []any{"EndTag", tok.Data}
					case DoctypeToken:
						row = []any{"DOCTYPE", nil, nil, nil, !tok.ForceQuirks}
						if tok.Data != "" {
							row[1] = tok.Data
						}
						for _, a := range tok.Attr {
							if a.Key == "public" {
								row[2] = a.Val
							} else {
								row[3] = a.Val
							}
						}
					}
					got = append(got, row)
				}
				if !reflect.DeepEqual(got, tc.Output) {
					failed++
					t.Errorf("%s:%d %s %q got %#v want %#v", filepath.Base(path), i+1, state, tc.Input, got, tc.Output)
				}
			}
		}
	}
	t.Logf("passed %d/%d token streams", total-failed, total)
}
