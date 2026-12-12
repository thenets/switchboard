package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Session statuses.
const (
	SessStarting = "starting"
	SessIdle     = "idle"
	SessBusy     = "busy"
	SessWaiting  = "waiting" // a prompt on screen needs Luiz
	SessExited   = "exited"
	SessLost     = "lost" // gone while the server was away
)

// Task statuses.
const (
	TaskQueued  = "queued"
	TaskRunning = "running"
	TaskWaiting = "waiting" // running, but its session waits on Luiz
	TaskDone    = "done"
	TaskFailed  = "failed"
	TaskLost    = "lost"
)

// Session is one agent running in a terminal held by the host.
type Session struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// Title is a short human name written by a model from the session's
	// work (titles.go); TitledAt is how many tasks had finished when it
	// was last checked.
	Title    string `json:"title,omitempty"`
	TitledAt int    `json:"titled_at,omitempty"`
	// TitleSet: Luiz named it by hand; the model never renames it then.
	TitleSet  bool   `json:"title_set,omitempty"`
	Agent     string `json:"agent"`
	Dir       string `json:"dir"`
	Terminal  string `json:"terminal"` // host terminal name
	Log       string `json:"log"`      // full terminal output
	Status    string `json:"status"`
	Prompt    string `json:"prompt,omitempty"`      // name of the prompt waiting on Luiz
	PromptTxt string `json:"prompt_text,omitempty"` // what it says on screen
	Primed    bool   `json:"primed"`                // standing instruction already sent
	ExitCode  string `json:"exit_code,omitempty"`
	// Container sessions: the container's name, and the outbox folder its
	// `switchboard speak` writes to (read up to OutboxRead bytes).
	Container  string `json:"container,omitempty"`
	Outbox     string `json:"outbox,omitempty"`
	OutboxRead int64  `json:"outbox_read,omitempty"`
	// PendingStart: the main session asked for this worker and Luiz has not
	// answered yet; there is no terminal. StartedBy says who asked.
	PendingStart bool   `json:"pending_start,omitempty"`
	StartedBy    string `json:"started_by,omitempty"`
	// StopAsked: the main session asked to close this worker and Luiz has
	// not answered yet (stop.go). StopWhy is its one-line reason. One per
	// session: asking again changes nothing.
	StopAsked *time.Time `json:"stop_asked,omitempty"`
	StopWhy   string     `json:"stop_why,omitempty"`
	// MainDevice is the main session's token (auth device), revoked at its end.
	MainDevice string `json:"main_device,omitempty"`
	// Channel is the channel this session works for ("" = main's own).
	Channel string `json:"channel,omitempty"`
	// Launching: the dispatcher is starting it (docker can take a while). It
	// holds the channel's one-session slot; the watcher leaves it alone.
	Launching bool      `json:"launching,omitempty"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	// Machine is the remote machine it runs on ("" = this server,
	// docs/machines.md). NodeSeq is the last journal record stored from
	// it, and NodeLogBytes the log's size right after that record: a log
	// longer than that after a crash is cut back, so records land exactly
	// once. NodeDone: its end was stored, nothing more will come.
	Machine        string `json:"machine,omitempty"`
	NodeSeq        uint64 `json:"node_seq,omitempty"`
	NodeLogBytes   int64  `json:"node_log_bytes,omitempty"`
	NodeDone       bool   `json:"node_done,omitempty"`
	MachineRemoved bool   `json:"machine_removed,omitempty"`
	// Stale and LastHeard are filled in on the way out, never stored: its
	// machine is unreachable, and when it was last heard from.
	Stale     bool       `json:"stale,omitempty"`
	LastHeard *time.Time `json:"last_heard,omitempty"`
	// ActiveAt is its last activity: started, set to work, waiting on
	// Luiz, a task ended, stopped. The app shows "Stopped 12 min ago".
	ActiveAt time.Time `json:"active_at"`

	// Mode is "structured" (the harness's events, through sb-relay, fold
	// into items: structured.go) or "terminal" (its TUI, screen-scraped).
	// ModeNote says why a session that could be structured is not.
	Mode           string `json:"mode,omitempty"`
	ModeNote       string `json:"mode_note,omitempty"`
	Harness        string `json:"harness,omitempty"`
	HarnessSession string `json:"harness_session,omitempty"`
	HarnessVersion string `json:"harness_version,omitempty"`
	// PromptReq and PromptSess: the harness's permission request the
	// session waits on, and the harness session that asked.
	PromptReq  string `json:"prompt_request,omitempty"`
	PromptSess string `json:"prompt_session,omitempty"`
}

func (s *Session) live() bool { return s.Status != SessExited && s.Status != SessLost }

// Task is one message sent to a session and the answer it got.
type Task struct {
	ID      string     `json:"id"`
	Session string     `json:"session"`
	Text    string     `json:"text"`
	Status  string     `json:"status"`
	Reply   string     `json:"reply,omitempty"`
	Note    string     `json:"note,omitempty"`
	Created time.Time  `json:"created"`
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`

	// Channel tasks (channels.go). A channel task waits in its channel's
	// queue without a session until the dispatcher gives it one.
	Channel   string     `json:"channel,omitempty"`
	Origin    string     `json:"origin,omitempty"`    // luiz, main, schedule, event
	Continues string     `json:"continues,omitempty"` // a session to continue, if still live
	Fresh     bool       `json:"fresh,omitempty"`     // wants a new session
	Route     string     `json:"route,omitempty"`     // main's one-line reason for routing it
	Schedule  string     `json:"schedule,omitempty"`  // the schedule that queued it
	Attempt   int        `json:"attempt,omitempty"`   // retries before this one
	RetryAt   *time.Time `json:"retry_at,omitempty"`  // not dispatched before then
	LimitMin  int        `json:"limit_min,omitempty"` // wall-clock limit once running
	// StartTries counts starts refused for lack of room (backoff).
	StartTries int `json:"start_tries,omitempty"`
	// Resolved: Luiz marked it resolved (the Tasks tab's Resolved section).
	Resolved bool `json:"resolved,omitempty"`
	// Voice: Luiz said it (the app dictated it). Raw is the transcript as
	// heard, kept only when the voice cleanup changed it into Text.
	Voice bool   `json:"voice,omitempty"`
	Raw   string `json:"raw,omitempty"`
	// Interrupted: a voice-conversation turn Luiz began by talking over
	// the spoken reply (barge-in); replies to his earlier messages were
	// not read aloud. Pasted as a line under the message.
	Interrupted bool `json:"interrupted,omitempty"`
	// Final is a structured session's exact last answer for the task (its
	// turn's last assistant text), whatever was spoken.
	Final string `json:"final,omitempty"`

	sawBusy    bool      // the session was seen working on it
	resubmits  int       // times its submit key was pressed again
	lastSubmit time.Time // the last time it was
	// submitLost: its text reached a machine's session but the submit
	// key may not have; pressed once the machine answers again.
	submitLost bool
	idleSince  time.Time // when the session went idle while it ran
}

func (t *Task) open() bool {
	return t.Status == TaskQueued || t.Status == TaskRunning || t.Status == TaskWaiting
}

// Event is one thing that happened, pushed to subscribers and appended to
// events.jsonl. The main session will consume these (TN-476).
type Event struct {
	Seq     int64     `json:"seq"`
	Time    time.Time `json:"time"`
	Type    string    `json:"type"`
	Session string    `json:"session,omitempty"`
	Task    string    `json:"task,omitempty"`
	Status  string    `json:"status,omitempty"`
	Text    string    `json:"text,omitempty"`
	// Channel is set on every event about a channel, its sessions or its
	// tasks; the main role only gets the summary ones (api.go).
	Channel  string `json:"channel,omitempty"`
	Schedule string `json:"schedule,omitempty"`
	// Data is structured detail some events carry (a permission's tool).
	Data map[string]any `json:"data,omitempty"`
	// Request is the action request an event is about (actions.go).
	Request string `json:"request,omitempty"`
}

// registry is what survives a restart.
type registry struct {
	Sessions  []*Session  `json:"sessions"`
	Tasks     []*Task     `json:"tasks"`
	Seq       int64       `json:"seq"`
	Settings  Settings    `json:"settings"`
	Profile   Profile     `json:"profile,omitempty"`
	Channels  []*Channel  `json:"channels,omitempty"`
	Schedules []*Schedule `json:"schedules,omitempty"`
	// Requests are the main session's action requests waiting for Luiz
	// (actions.go).
	Requests []*ActionRequest `json:"requests,omitempty"`
}

func loadRegistry(path string) (*registry, error) {
	r := &registry{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, r); err != nil {
		return nil, err
	}
	for _, sess := range r.Sessions {
		if sess.ActiveAt.IsZero() { // from before active_at existed
			sess.ActiveAt = sess.Updated
		}
	}
	return r, nil
}

func (r *registry) save(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func newID(prefix string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func ensureDir(path string) error { return os.MkdirAll(filepath.Dir(path), 0o700) }
