package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// One file is one uninterrupted owner conversation. Each round is a synthetic
// provider response, never a recorded request, credential or real conversation.
type interactionScenario struct {
	Language string
	Busy     bool
	Turns    []interactionStep
}
type interactionStep struct {
	User                     string
	Chat                     bool
	History                  string
	Forced                   bool
	Rounds                   []interactionRound
	Reply, Speech, Objective string
	Cards, Drafts, Reports   int
	Hangup, Failed           bool
}
type interactionRound struct {
	Tool           string
	Input          json.RawMessage
	ResultContains string
	ToolError      bool
	Text, Spoken   string
	Failure        bool
}

type replayTransport struct {
	step     interactionStep
	language string
	count    int
	err      error
}

// This transport cannot dial a socket. Unexpected requests are test failures,
// even if the simulated user expects the assistant to fail.
func (r *replayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	response, err := r.respond(req)
	if err != nil {
		r.err = err
	}
	return response, err
}

func (r *replayTransport) respond(req *http.Request) (*http.Response, error) {
	if req.Method != "POST" || req.URL.Path != "/v1/messages" || r.count >= len(r.step.Rounds) {
		return nil, fmt.Errorf("unexpected provider request %s %s round %d", req.Method, req.URL.Path, r.count+1)
	}
	var body struct {
		Messages []struct {
			Role    string
			Content []struct {
				Type, Text, Name string
				ID               string
				ToolID           string `json:"tool_use_id"`
				IsError          bool   `json:"is_error"`
				Content          json.RawMessage
			}
		}
		Tools  []struct{ Name string }
		Choice struct{ Name, Type string } `json:"tool_choice"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	if len(body.Messages) != 1+2*r.count || body.Messages[0].Role != "user" || len(body.Messages[0].Content) != 1 {
		return nil, fmt.Errorf("invalid conversation shape at round %d", r.count+1)
	}
	var input struct {
		User     string
		Voice    bool
		Language string                  `json:"response_language"`
		History  []struct{ User string } `json:"recent_newest_first"`
	}
	if err := json.Unmarshal([]byte(body.Messages[0].Content[0].Text), &input); err != nil {
		return nil, err
	}
	if input.User != r.step.User || input.Voice == r.step.Chat || input.Language != r.language {
		return nil, fmt.Errorf("wrong user, voice flag or response language: %+v", input)
	}
	if r.step.History != "" && (len(input.History) == 0 || input.History[0].User != r.step.History) {
		return nil, fmt.Errorf("missing preceding turn %q", r.step.History)
	}
	if r.step.Forced {
		if body.Choice.Type != "tool" || body.Choice.Name != "propose_worker" || len(body.Tools) != 1 || body.Tools[0].Name != "propose_worker" {
			return nil, fmt.Errorf("harness consultation was not restricted to proposal")
		}
	} else if body.Choice.Type != "" {
		return nil, fmt.Errorf("unexpected forced tool %s", body.Choice.Name)
	}
	if r.count > 0 {
		prev := r.step.Rounds[r.count-1]
		assistant := body.Messages[len(body.Messages)-2]
		if assistant.Role != "assistant" || len(assistant.Content) != 1 || assistant.Content[0].Type != "tool_use" || assistant.Content[0].Name != prev.Tool || assistant.Content[0].ID != fmt.Sprintf("call_%d", r.count) {
			return nil, fmt.Errorf("missing assistant tool call %s", prev.Tool)
		}
		msg := body.Messages[len(body.Messages)-1]
		if msg.Role != "user" || len(msg.Content) != 1 {
			return nil, fmt.Errorf("missing tool result")
		}
		result := msg.Content[0]
		if result.Type != "tool_result" || result.ToolID != fmt.Sprintf("call_%d", r.count) || result.IsError != prev.ToolError || !strings.Contains(string(result.Content), prev.ResultContains) {
			return nil, fmt.Errorf("unexpected result of %s: %+v", prev.Tool, result)
		}
	}
	round := r.step.Rounds[r.count]
	if round.Tool != "" && round.Tool != "unknown_action" {
		found := false
		for _, tool := range body.Tools {
			if tool.Name == round.Tool {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("scripted tool %s was not offered", round.Tool)
		}
	}
	r.count++
	status := 200
	stop := "end_turn"
	var block any
	switch {
	case round.Failure:
		status = 503
	case round.Tool != "":
		stop = "tool_use"
		block = map[string]any{"type": "tool_use", "id": fmt.Sprintf("call_%d", r.count), "name": round.Tool, "input": round.Input}
	default:
		text := round.Text
		if round.Spoken != "" {
			b, _ := json.Marshal(map[string]string{"text": text, "spoken": round.Spoken})
			text = string(b)
		}
		block = map[string]any{"type": "text", "text": text}
	}
	data, err := json.Marshal(map[string]any{"id": "msg_replay", "type": "message", "role": "assistant", "model": "offline", "content": []any{block}, "stop_reason": stop, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1}})
	if err != nil {
		return nil, err
	}
	if round.Failure {
		data = []byte(`{"type":"error","error":{"type":"api_error","message":"synthetic outage"}}`)
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(data))), Request: req}, nil
}

func TestAgentInteractionReplay(t *testing.T) {
	files, err := filepath.Glob("testdata/interactions/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("missing interaction fixtures", err)
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var story interactionScenario
			dec := json.NewDecoder(strings.NewReader(string(data)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&story); err != nil {
				t.Fatal(err)
			}
			if dec.Decode(new(any)) != io.EOF || len(story.Turns) == 0 || story.Language == "" {
				t.Fatal("invalid scenario")
			}
			s := assistantChannel(t)
			s.reg.Profile.Language = story.Language
			a := newAPICaller(t, s)
			if story.Busy {
				s.reg.Sessions = append(s.reg.Sessions, &Session{ID: "worker", Agent: "codex", Status: SessBusy, Dir: s.reg.Channels[0].Dir, Channel: "ch", ChannelRestricted: true})
				s.reg.Tasks = append(s.reg.Tasks, &Task{ID: "already-running", Channel: "ch", Session: "worker", Origin: OriginLuiz, Status: TaskRunning, Text: "Check formatter", Created: s.now()})
			}
			for i, step := range story.Turns {
				if step.User == "" {
					t.Fatal("empty turn")
				}
				tr := &replayTransport{step: step, language: story.Language}
				client := anthropic.NewClient(option.WithAPIKey("fixture"), option.WithBaseURL("https://offline.invalid"), option.WithMaxRetries(0), option.WithHTTPClient(&http.Client{Transport: tr}))
				s.cfg.ChannelAssistant = testAssistant(func(input string, call func(string, json.RawMessage) (string, error)) (string, error) {
					return answerChannelMessages(context.Background(), client, input, call)
				})
				turn := interactionTurn(t, a, step.User, !step.Chat)
				if tr.err != nil || tr.count != len(step.Rounds) {
					t.Fatalf("turn %d consumed %d/%d responses: %v", i+1, tr.count, len(step.Rounds), tr.err)
				}
				status := TaskDone
				if step.Failed {
					status = TaskFailed
				} else if step.Objective != "" {
					status = TaskWaiting
				}
				if turn.Status != status || turn.Session != "" || turn.HungUp != step.Hangup || turn.Reply != step.Reply || (turn.Delegation != nil) != (step.Objective != "") || turn.Delegation != nil && turn.Delegation.Objective != step.Objective {
					t.Fatalf("turn %d unexpected outcome: status=%s reply=%q note=%q assignment=%+v", i+1, turn.Status, turn.Reply, turn.Note, turn.Delegation)
				}
				if len(s.delegationCards()) != step.Cards || len(s.reg.Plans) != step.Drafts || len(s.reg.Bugs) != step.Reports || s.nextChannelTaskLocked("ch", s.now()) != nil {
					t.Fatalf("turn %d unexpected effects: cards=%d drafts=%d reports=%d", i+1, len(s.delegationCards()), len(s.reg.Plans), len(s.reg.Bugs))
				}
				if story.Busy && s.reg.Tasks[0].Status != TaskRunning {
					t.Fatalf("turn %d interrupted unrelated work", i+1)
				}
				var speech []string
				ends := 0
				for _, e := range recordedEvents(t, s) {
					if e.Task != turn.ID {
						continue
					}
					if e.Type == "speak" {
						speech = append(speech, e.Text)
					}
					if e.Type == "voice.end" {
						ends++
					}
					if forMain(e) {
						t.Fatalf("turn %d leaked %s to Main", i+1, e.Type)
					}
				}
				if len(speech) > 1 || strings.Join(speech, "") != step.Speech || ends > 1 || (ends == 1) != step.Hangup {
					t.Fatalf("turn %d speech=%q hangups=%d", i+1, speech, ends)
				}
			}
		})
	}
}
