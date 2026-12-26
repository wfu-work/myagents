package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"myagents/internal/agent"
	"strings"
	"testing"
)

type inputBuffer struct{ bytes.Buffer }

func (*inputBuffer) Close() error { return nil }
func TestRequestsAndStreaming(t *testing.T) {
	var events []agent.Event
	buf := &inputBuffer{}
	c := &client{in: buf, emit: func(e agent.Event) { events = append(events, e) }, approvals: map[string]pending{}}
	receive := func(body string) {
		var p packet
		if e := json.Unmarshal([]byte(body), &p); e != nil {
			t.Fatal(e)
		}
		c.receive(p)
	}
	receive(`{"method":"item/agentMessage/delta","params":{"threadId":"t","turnId":"q","itemId":"m","delta":"hello"}}`)
	if len(events) != 1 || events[0].Thread != "t" || events[0].Text != "hello" || !events[0].Delta {
		t.Fatal("stream lost")
	}
	receive(`{"method":"item/commandExecution/requestApproval","id":"abc","params":{"threadId":"t","turnId":"q","itemId":"c","command":"test","cwd":"/project"}}`)
	id := events[1].Request.ID
	if c.Decide(context.Background(), "another", id, true) == nil {
		t.Fatal("wrong thread approved")
	}
	if c.Decide(context.Background(), "t", id, true) != nil || !strings.Contains(buf.String(), `"id":"abc"`) || !strings.Contains(buf.String(), `"decision":"accept"`) {
		t.Fatal("request not matched")
	}
	if c.Decide(context.Background(), "t", id, true) == nil {
		t.Fatal("duplicate approval")
	}
	buf.Reset()
	receive(`{"method":"item/fileChange/requestApproval","id":123,"params":{"threadId":"t","turnId":"q","itemId":"f","grantRoot":"/project"}}`)
	next := events[2].Request.ID
	receive(`{"method":"serverRequest/resolved","params":{"threadId":"t","requestId":123}}`)
	if c.Decide(context.Background(), "t", next, true) == nil {
		t.Fatal("approval outlived request")
	}
	receive(`{"method":"item/permissions/requestApproval","id":55,"params":{"threadId":"t","turnId":"q"}}`)
	if strings.Contains(buf.String(), "accept") || !strings.Contains(buf.String(), "-32601") {
		t.Fatal("unexpected permission granted")
	}
}
