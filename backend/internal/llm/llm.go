// Package llm wraps the Anthropic Go SDK: streamed requests with server-side
// refusal fallback, usage accounting, and readable error messages.
package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github-summariser/internal/memory"
)

type Client struct {
	api   anthropic.Client
	Model string
	HasKey bool
}

func New(apiKey, model string) *Client {
	opts := []option.RequestOption{option.WithMaxRetries(4)}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	return &Client{api: anthropic.NewClient(opts...), Model: model, HasKey: apiKey != ""}
}

// Callbacks receive streamed deltas. Either may be nil.
type Callbacks struct {
	OnText     func(string)
	OnThinking func(string)
}

// SupportsFallback reports whether the model offers server-side refusal fallback.
// Haiku models don't, and their requests must not carry the fallbacks parameter.
func SupportsFallback(model string) bool {
	return !strings.HasPrefix(model, "claude-haiku")
}

// prepare fills in the model and, where supported, opts into server-side
// fallback so a policy decline is re-served by a fallback model inside the
// same call instead of failing the request.
func (c *Client) prepare(params anthropic.BetaMessageNewParams) anthropic.BetaMessageNewParams {
	if params.Model == "" {
		params.Model = anthropic.Model(c.Model)
	}
	if SupportsFallback(string(params.Model)) {
		params.Betas = append(params.Betas, anthropic.AnthropicBetaServerSideFallback2026_07_01)
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	return params
}

// Stream sends one streamed Messages request and returns the accumulated message.
func (c *Client) Stream(ctx context.Context, params anthropic.BetaMessageNewParams, cb Callbacks) (*anthropic.BetaMessage, error) {
	if !c.HasKey {
		return nil, ErrNoKey
	}
	params = c.prepare(params)

	stream := c.api.Beta.Messages.NewStreaming(ctx, params)
	defer stream.Close()
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return nil, err
		}
		if cb.OnText == nil && cb.OnThinking == nil {
			continue
		}
		if delta, ok := ev.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			switch d := delta.Delta.AsAny().(type) {
			case anthropic.BetaTextDelta:
				if cb.OnText != nil {
					cb.OnText(d.Text)
				}
			case anthropic.BetaThinkingDelta:
				if cb.OnThinking != nil && d.Thinking != "" {
					cb.OnThinking(d.Thinking)
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	return &msg, nil
}

// Text joins every text block in the message.
func Text(msg *anthropic.BetaMessage) string {
	var b strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func UsageOf(msg *anthropic.BetaMessage) memory.Usage {
	return memory.Usage{
		InputTokens:      msg.Usage.InputTokens,
		OutputTokens:     msg.Usage.OutputTokens,
		CacheReadTokens:  msg.Usage.CacheReadInputTokens,
		CacheWriteTokens: msg.Usage.CacheCreationInputTokens,
	}
}

// lastFallback returns the index of the final fallback block, or -1.
func lastFallback(msg *anthropic.BetaMessage) int {
	idx := -1
	for i, block := range msg.Content {
		if block.Type == "fallback" {
			idx = i
		}
	}
	return idx
}

// HistoryParam converts a response to the assistant turn to append to history.
// After a mid-output fallback, blocks the declining model left before the final
// fallback boundary (thinking, tool calls, unpaired server tool calls) are not
// echoed back; text and the fallback block itself are kept in place.
func HistoryParam(msg *anthropic.BetaMessage) anthropic.BetaMessageParam {
	boundary := lastFallback(msg)
	if boundary < 0 {
		return msg.ToParam()
	}
	paired := map[string]bool{}
	for _, block := range msg.Content {
		if block.ToolUseID != "" && strings.HasSuffix(block.Type, "_tool_result") {
			paired[block.ToolUseID] = true
		}
	}
	var kept []anthropic.BetaContentBlockParamUnion
	for i, block := range msg.Content {
		if i < boundary {
			switch block.Type {
			case "text":
			case "server_tool_use":
				if !paired[block.ID] {
					continue
				}
			case "thinking", "redacted_thinking", "tool_use":
				continue
			default:
				if !strings.HasSuffix(block.Type, "_tool_result") {
					continue
				}
			}
		}
		kept = append(kept, block.ToParam())
	}
	return anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: kept}}
}

// ToolUses returns the client tool calls the final model made (after any fallback boundary).
func ToolUses(msg *anthropic.BetaMessage) []anthropic.BetaToolUseBlock {
	boundary := lastFallback(msg)
	var out []anthropic.BetaToolUseBlock
	for i, block := range msg.Content {
		if i < boundary {
			continue
		}
		if tu, ok := block.AsAny().(anthropic.BetaToolUseBlock); ok {
			out = append(out, tu)
		}
	}
	return out
}

var ErrNoKey = errors.New("ANTHROPIC_API_KEY is not set. Add it to backend/.env and restart the backend.")

// Describe turns SDK and context errors into a sentence for the UI.
func Describe(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrNoKey) {
		return err.Error()
	}
	if errors.Is(err, context.Canceled) {
		return "Stopped."
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case 400:
			return fmt.Sprintf("Anthropic rejected the request (400): %s", shortMessage(apiErr))
		case 401:
			return "Anthropic rejected the API key (401). Check ANTHROPIC_API_KEY in backend/.env and restart the backend."
		case 403:
			return "This API key doesn't have permission for the request (403)."
		case 404:
			return "The model isn't available to this API key (404). Check ANTHROPIC_MODEL in backend/.env."
		case 413:
			return "The request was too large for the model (413)."
		case 429:
			return "Anthropic rate limit reached (429). Wait a minute and try again."
		case 529:
			return "Anthropic is overloaded right now (529). Try again shortly."
		default:
			if apiErr.StatusCode >= 500 {
				return fmt.Sprintf("Anthropic had a server error (%d). Try again shortly.", apiErr.StatusCode)
			}
			return fmt.Sprintf("Anthropic API error (%d): %s", apiErr.StatusCode, shortMessage(apiErr))
		}
	}
	return err.Error()
}

// Fatal reports whether retrying other requests in the same job is pointless.
func Fatal(err error) bool {
	if errors.Is(err, ErrNoKey) || errors.Is(err, context.Canceled) {
		return true
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case 401, 403, 404:
			return true
		}
	}
	return false
}

func shortMessage(e *anthropic.Error) string {
	msg := e.Error()
	if len(msg) > 400 {
		msg = msg[:400] + "…"
	}
	return msg
}
