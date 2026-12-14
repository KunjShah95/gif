package agent

import (
	"context"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

type capReqClient struct{ req llm.Request }

func (c *capReqClient) Complete(_ context.Context, req llm.Request) (llm.Response, error) {
	c.req = req
	return llm.Response{Text: "done"}, nil
}

// Pi --thinking parity: the configured level rides every main-loop
// request; unset stays empty (provider default).
func TestReasoningEffortForwardedToClient(t *testing.T) {
	c := &capReqClient{}
	res, err := RunWithOptions(context.Background(), c, "task", Budget{MaxTurns: 3}, Options{
		Verify:          func(context.Context) bool { return true },
		ReasoningEffort: "high",
	})
	if err != nil || res.Status != StatusDone {
		t.Fatalf("%v %+v", err, res)
	}
	if c.req.ReasoningEffort != "high" {
		t.Fatalf("request ReasoningEffort = %q, want high", c.req.ReasoningEffort)
	}

	c2 := &capReqClient{}
	_, err = RunWithOptions(context.Background(), c2, "task", Budget{MaxTurns: 3}, Options{
		Verify: func(context.Context) bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if c2.req.ReasoningEffort != "" {
		t.Fatalf("unset thinking must stay empty, got %q", c2.req.ReasoningEffort)
	}
}
