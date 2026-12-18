package llm

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Fake is a scripted model for tests. Each call to Chat returns the next
// step. Requests are recorded.
type Fake struct {
	mu       sync.Mutex
	Steps    []FakeStep
	Requests []Request
}

// FakeStep is one scripted answer: either a response or an error.
type FakeStep struct {
	Response Response
	Err      error
	// Func, if set, computes the answer from the request.
	Func func(Request) (Response, error)
}

func (f *Fake) Chat(ctx context.Context, req Request) (Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	f.Requests = append(f.Requests, req)
	if len(f.Steps) == 0 {
		return Response{}, errors.New("Schein-Modell hat keine weitere Antwort")
	}
	s := f.Steps[0]
	f.Steps = f.Steps[1:]
	if s.Func != nil {
		return s.Func(req)
	}
	return s.Response, s.Err
}

// Calls returns how many requests the fake has seen.
func (f *Fake) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.Requests)
}

// Text builds a final answer without tool calls.
func Text(s string) FakeStep {
	return FakeStep{Response: Response{Message: Message{Role: "assistant", Content: s}, TokensIn: 100, TokensOut: 20}}
}

// Call builds an answer that asks for tools. Arguments come in pairs of
// name and JSON arguments.
func Call(nameArgs ...string) FakeStep {
	m := Message{Role: "assistant"}
	for i := 0; i+1 < len(nameArgs); i += 2 {
		m.ToolCalls = append(m.ToolCalls, ToolCall{
			ID:       fmt.Sprintf("c_%d_%s", i/2+1, nameArgs[i]),
			Type:     "function",
			Function: FunctionCall{Name: nameArgs[i], Arguments: nameArgs[i+1]},
		})
	}
	return FakeStep{Response: Response{Message: m, TokensIn: 100, TokensOut: 20}}
}
