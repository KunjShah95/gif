package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAttachStreamsRunEvents(t *testing.T) {
	_, fr, srv := newTestAPI(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var buf bytes.Buffer
	done := make(chan error, 1)
	go func() {
		id, err := apiCreateRun(ctx, srv.URL, testToken, apiRunRequest{Task: "fix it", Mode: "readonly"})
		if err != nil {
			done <- err
			return
		}
		if got := <-fr.seen; got.Mode != "readonly" {
			done <- fmt.Errorf("runner saw mode %q, want readonly", got.Mode)
			return
		}
		close(fr.release)
		done <- apiStreamRun(ctx, srv.URL, testToken, id, &buf)
	}()
	if err := <-done; err != nil {
		t.Fatalf("attach: %v (output=%q)", err, buf.String())
	}
	out := buf.String()
	if !strings.Contains(out, "working") {
		t.Fatalf("attach output should render the llm event: %q", out)
	}
	if !strings.Contains(out, "status=done") {
		t.Fatalf("attach output should render the finish: %q", out)
	}
}

func TestAttachFollowFinishedRunAndList(t *testing.T) {
	_, fr, srv := newTestAPI(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	id, err := apiCreateRun(ctx, srv.URL, testToken, apiRunRequest{Task: "follow me"})
	if err != nil {
		t.Fatal(err)
	}
	<-fr.seen
	close(fr.release)
	// Wait until the server reports the run finished, then follow it:
	// the SSE handler replays stored events and ends the stream.
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body := call(t, srv, "GET", "/api/runs/"+id, "", nil)
		if code == 200 && !strings.Contains(body, `"status":"running"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run never finished: %s", body)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var buf bytes.Buffer
	if err := apiStreamRun(ctx, srv.URL, testToken, id, &buf); err != nil {
		t.Fatalf("follow: %v", err)
	}
	if !strings.Contains(buf.String(), "status=done") {
		t.Fatalf("follow replay missing finish: %q", buf.String())
	}
	var list bytes.Buffer
	if err := apiListRuns(ctx, srv.URL, testToken, &list); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(list.String(), id) || !strings.Contains(list.String(), "follow me") {
		t.Fatalf("list should contain the run: %q", list.String())
	}
}

func TestAttachCancelRun(t *testing.T) {
	_, fr, srv := newTestAPI(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	id, err := apiCreateRun(ctx, srv.URL, testToken, apiRunRequest{Task: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	<-fr.seen // the slow runner only ends on cancellation
	if err := apiCancelRun(ctx, srv.URL, testToken, id); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, body := call(t, srv, "GET", "/api/runs/"+id, "", nil)
		if !strings.Contains(body, `"status":"running"`) {
			if !strings.Contains(body, "cancelled") {
				t.Fatalf("cancelled run should report cancelled: %s", body)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run still running after cancel: %s", body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
