package claude

import "encoding/json"

// emptySchema is what a broken tool schema or tool-call argument becomes:
// valid, harmless, and exactly what a tool with no parameters already looks
// like on the wire. (A slice can't be a Go const, hence var.)
var emptySchema = json.RawMessage(`{}`)

// Sanitize replaces every invalid or empty json.RawMessage this request
// carries (tool schemas, tool_use call arguments) with "{}" before the
// request is encoded.
//
// json.RawMessage does no validation on write — a hand-typed tool schema
// missing a closing brace, or a tool-call argument that round-tripped
// through something that left it empty, sits there looking fine until
// encoding/json actually tries to marshal it, at which point it calls
// compact() on the raw bytes and fails with "unexpected end of JSON input".
// That single bad field then fails Marshal for the *entire* request,
// including every other message in the conversation — Sanitize is the
// choke point that stops one bad record from taking down a whole turn.
//
// It never mutates the slices/structs it was given: a field only gets
// replaced in a freshly allocated copy, so callers can pass a shared,
// cached []Tool (e.g. the agent's static tool list) without a data race.
func (r *Request) Sanitize() {
	r.Tools = sanitizeTools(r.Tools)
	r.Messages = sanitizeMessages(r.Messages)
}

func sanitizeTools(tools []Tool) []Tool {
	dirty := -1
	for i, t := range tools {
		if !validRaw(t.InputSchema) {
			dirty = i
			break
		}
	}
	if dirty < 0 {
		return tools
	}
	out := make([]Tool, len(tools))
	copy(out, tools)
	for i := dirty; i < len(out); i++ {
		if !validRaw(out[i].InputSchema) {
			out[i].InputSchema = emptySchema
		}
	}
	return out
}

func sanitizeMessages(msgs []Message) []Message {
	for mi, m := range msgs {
		for bi, b := range m.Content {
			if b.Type == "tool_use" && !validRaw(b.Input) {
				return sanitizeMessagesFrom(msgs, mi, bi)
			}
		}
	}
	return msgs
}

// sanitizeMessagesFrom copies msgs starting from the first bad block found
// at (fromMsg, fromBlock) onward — everything before it is already known
// clean and reused as is.
func sanitizeMessagesFrom(msgs []Message, fromMsg, fromBlock int) []Message {
	out := make([]Message, len(msgs))
	copy(out, msgs)
	for mi := fromMsg; mi < len(out); mi++ {
		content := out[mi].Content
		start := 0
		if mi == fromMsg {
			start = fromBlock
		}
		changed := false
		for bi := start; bi < len(content); bi++ {
			if content[bi].Type == "tool_use" && !validRaw(content[bi].Input) {
				changed = true
				break
			}
		}
		if !changed {
			continue
		}
		blocks := make([]Block, len(content))
		copy(blocks, content)
		for bi := start; bi < len(blocks); bi++ {
			if blocks[bi].Type == "tool_use" && !validRaw(blocks[bi].Input) {
				blocks[bi].Input = emptySchema
			}
		}
		out[mi].Content = blocks
	}
	return out
}

// validRaw treats a RawMessage as valid when it is either empty (nil/len 0,
// which marshals fine as "null" via RawMessage's own nil check... except a
// non-nil empty slice does NOT take that branch, so it must be caught here
// too) or syntactically complete JSON.
func validRaw(m json.RawMessage) bool {
	if len(m) == 0 {
		return false
	}
	return json.Valid(m)
}
