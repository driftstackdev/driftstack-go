package driftstack

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// POST /v1/agent-sessions/:id/pause-task and /resume-task: the
// request the SDK puts on the wire (an empty object, the id escaped, never the
// challenge /resume route) and that each answer decodes.
func TestAgentSessions_PauseTask_PostsToPauseTaskWithAnEmptyBody(t *testing.T) {
	t.Parallel()
	var method, path, body string
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		body = decodeBody(t, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(PauseAgentTaskResponse{Status: "pausing", SessionID: "agt 1"})
	})
	out, err := client.AgentSessions.PauseTask(context.Background(), "agt 1")
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" || path != "/v1/agent-sessions/agt%201/pause-task" {
		t.Errorf("request = %s %s, want POST /v1/agent-sessions/agt%%201/pause-task", method, path)
	}
	if body != "{}" {
		t.Errorf("body = %q, want {}", body)
	}
	if out.Status != "pausing" || out.SessionID != "agt 1" {
		t.Errorf("unexpected response: %+v", out)
	}
}

func TestAgentSessions_ResumeTask_PostsToResumeTaskNotTheChallengeResume(t *testing.T) {
	t.Parallel()
	var method, path, body string
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		body = decodeBody(t, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(ResumeAgentTaskResponse{Status: "resumed", SessionID: "agt_1"})
	})
	out, err := client.AgentSessions.ResumeTask(context.Background(), "agt_1")
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" || path != "/v1/agent-sessions/agt_1/resume-task" {
		t.Errorf("request = %s %s, want POST /v1/agent-sessions/agt_1/resume-task", method, path)
	}
	if body != "{}" {
		t.Errorf("body = %q, want {}", body)
	}
	if out.Status != "resumed" {
		t.Errorf("status = %q, want resumed", out.Status)
	}
}

// Nothing was paused is an ordinary 200, not an error a caller must special-case.
func TestAgentSessions_ResumeTask_NotPausedIsASuccess(t *testing.T) {
	t.Parallel()
	_, client := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ResumeAgentTaskResponse{Status: "not_paused", SessionID: "agt_1"})
	})
	out, err := client.AgentSessions.ResumeTask(context.Background(), "agt_1")
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "not_paused" {
		t.Errorf("status = %q, want not_paused", out.Status)
	}
}
