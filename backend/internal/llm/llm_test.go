package llm

import (
	"encoding/json"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const sample = `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"tool_use","stop_sequence":null,
"usage":{"input_tokens":10,"output_tokens":5},
"content":[
 {"type":"thinking","thinking":"plan","signature":"sig-a"},
 {"type":"text","text":"Let me look."},
 {"type":"tool_use","id":"toolu_1","name":"read_file","input":{"path":"main.go"}}
]}`

const sampleFallback = `{"id":"msg_2","type":"message","role":"assistant","model":"claude-opus-5","stop_reason":"tool_use","stop_sequence":null,
"usage":{"input_tokens":10,"output_tokens":5},
"content":[
 {"type":"thinking","thinking":"","signature":"sig-old"},
 {"type":"text","text":"Partial "},
 {"type":"tool_use","id":"toolu_old","name":"read_file","input":{"path":"x"}},
 {"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-5"}},
 {"type":"thinking","thinking":"","signature":"sig-new"},
 {"type":"tool_use","id":"toolu_new","name":"search_code","input":{"query":"main"}}
]}`

func roundTrip(t *testing.T, p anthropic.BetaMessageParam) string {
	t.Helper()
	first, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var back anthropic.BetaMessageParam
	if err := json.Unmarshal(first, &back); err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("round trip changed history:\n%s\n%s", first, second)
	}
	return string(first)
}

func TestHistoryRoundTrip(t *testing.T) {
	var msg anthropic.BetaMessage
	if err := json.Unmarshal([]byte(sample), &msg); err != nil {
		t.Fatal(err)
	}
	out := roundTrip(t, HistoryParam(&msg))
	t.Log(out)
	if calls := ToolUses(&msg); len(calls) != 1 || calls[0].JSON.Input.Raw() != `{"path":"main.go"}` {
		t.Fatalf("tool uses = %+v", calls)
	}
}

func TestHistoryAfterFallback(t *testing.T) {
	var msg anthropic.BetaMessage
	if err := json.Unmarshal([]byte(sampleFallback), &msg); err != nil {
		t.Fatal(err)
	}
	out := roundTrip(t, HistoryParam(&msg))
	t.Log(out)
	var decoded struct {
		Content []map[string]any `json:"content"`
	}
	json.Unmarshal([]byte(out), &decoded)
	var types []string
	for _, b := range decoded.Content {
		types = append(types, b["type"].(string))
	}
	want := []string{"text", "fallback", "thinking", "tool_use"}
	if len(types) != len(want) {
		t.Fatalf("types = %v, want %v", types, want)
	}
	for i := range want {
		if types[i] != want[i] {
			t.Fatalf("types = %v, want %v", types, want)
		}
	}
	calls := ToolUses(&msg)
	if len(calls) != 1 || calls[0].ID != "toolu_new" {
		t.Fatalf("tool uses after fallback = %+v", calls)
	}
}

func TestFallbackOnlyWhereSupported(t *testing.T) {
	for model, want := range map[string]bool{"claude-haiku-5-5": false, "claude-opus-5-5": true, "claude-sonnet-5-5": true} {
		c := &Client{Model: model, HasKey: true}
		body, err := json.Marshal(c.prepare(anthropic.BetaMessageNewParams{MaxTokens: 10}))
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		json.Unmarshal(body, &decoded)
		_, has := decoded["fallbacks"]
		if has != want || decoded["model"] != model {
			t.Errorf("%s: fallbacks present = %v, want %v (body %s)", model, has, want, body)
		}
	}
}
