package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/fsutil"
	"switchboard/internal/native"
	"switchboard/internal/redact"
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
	ChannelRestricted bool `json:"channel_restricted,omitempty"`

	ReplacedBy          string `json:"replaced_by,omitempty"`
	RecoveryAttempted   bool   `json:"recovery_attempted,omitempty"`
	RecoveryRetried     bool   `json:"recovery_retried,omitempty"` // a retry has already been granted for this loss
	Recovering          bool   `json:"recovering,omitempty"`       // replacement has not reached ready
	LostPrompt          bool   `json:"lost_prompt,omitempty"`
	Persistent          bool   `json:"persistent,omitempty"` // relay launched with persistent storage
	resume, previousLog string // launch inputs only
	wasContainer        bool

	SSHError  string `json:"ssh_error,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	// Title is a short human name written by a model from the session's
	// work (titles.go); TitledAt is how many tasks had finished when it
	// was last checked.
	Title    string `json:"title,omitempty"`
	TitledAt int    `json:"titled_at,omitempty"`
	// TitleSet: Luiz named it by hand; the model never renames it then.
	TitleSet bool   `json:"title_set,omitempty"`
	Agent    string `json:"agent"`
	Dir      string `json:"dir"`
	Terminal string `json:"terminal"` // host terminal name
	Log      string `json:"log"`      // full terminal output
	// LogPipe is what writes Log for a local session: "pipe-log" (capped,
	// rotated: retention.go) or "" (the old `cat >>`, replaced at start).
	LogPipe    string `json:"log_pipe,omitempty"`
	Status     string `json:"status"`
	Prompt     string `json:"prompt,omitempty"`      // name of the prompt waiting on Luiz
	PromptTxt  string `json:"prompt_text,omitempty"` // what it says on screen
	Primed     bool   `json:"primed"`                // standing instruction already sent
	ExitCode   string `json:"exit_code,omitempty"`
	StartError string `json:"start_error,omitempty"`
	// Local workers share an outbox with the server, read up to OutboxRead bytes.
	legacyHost       bool   // reattached without the session's switchboard shim
	containerRemoved bool   // firewall containment already removed the labeled container
	Container        string `json:"container,omitempty"`
	Outbox           string `json:"outbox,omitempty"`
	OutboxRead       int64  `json:"outbox_read,omitempty"`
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
	MainDevice   string `json:"main_device,omitempty"`
	MainBackend  string `json:"main_backend,omitempty"`
	MainProtocol int    `json:"main_protocol,omitempty"`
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
	logFilter      redact.Stream
	NodeLogBytes   int64 `json:"node_log_bytes,omitempty"`
	NodeDone       bool  `json:"node_done,omitempty"`
	MachineRemoved bool  `json:"machine_removed,omitempty"`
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
	// Published as an immutable snapshot. Older clients see the first prompt.
	Permissions []native.Prompt   `json:"permissions,omitempty"`
	answering   map[string]string // request -> relay command awaiting confirmation
	// PromptReq and PromptSess: the harness's permission request the
	// session waits on, and the harness session that asked.
	PromptReq      string           `json:"prompt_request,omitempty"`
	PromptSess     string           `json:"prompt_session,omitempty"`
	Incidents      []WorkerIncident `json:"incidents,omitempty"` // API snapshots only
	watchdogRaw    int64            // raw cursor waiting for a watchdog checkpoint
	watchdogScreen bool             // current terminal screen has been observed
}

func (s *Session) live() bool { return s.Status != SessExited && s.Status != SessLost }

// Task is one message sent to a session and the answer it got.
type Task struct {
	Delegation *ChannelDelegation `json:"delegation,omitempty"`
	Question   *ChannelQuestion   `json:"channel_question,omitempty"`
	AnswerTo   string             `json:"answer_to,omitempty"`

	// Assistant is a channel conversation turn handled outside the harness.
	Assistant         bool        `json:"assistant,omitempty"`
	MainTurn          string      `json:"main_turn,omitempty"` // owner task that authorized a dispatch
	MainOp            string      `json:"main_op,omitempty"`
	MainClaimed       bool        `json:"main_claimed,omitempty"`
	MainCompleted     bool        `json:"main_completed,omitempty"`
	MainResultSeq     int64       `json:"main_result_seq,omitempty"`
	MainHandled       bool        `json:"main_handled,omitempty"`
	MainReplyTo       string      `json:"main_reply_to,omitempty"`
	OwnerDevice       string      `json:"owner_device,omitempty"`
	ResentAs          string      `json:"resent_as,omitempty"`
	ProjectJob        *projectJob `json:"project_job,omitempty"`
	ErrorCode         string      `json:"error_code,omitempty"`
	SSHAgent          string      `json:"ssh_agent,omitempty"`
	SSHMachine        string      `json:"ssh_machine,omitempty"`
	DeliveryUncertain bool        `json:"delivery_uncertain,omitempty"`
	ID                string      `json:"id"`
	Session           string      `json:"session"`
	Text              string      `json:"text"`
	Status            string      `json:"status"`
	Reply             string      `json:"reply,omitempty"`
	Note              string      `json:"note,omitempty"`
	Created           time.Time   `json:"created"`
	Started           *time.Time  `json:"started,omitempty"`
	Ended             *time.Time  `json:"ended,omitempty"`

	ProjectScope *projectTaskScope `json:"project_scope,omitempty"`

	// Channel tasks (channels.go). A channel task waits in its channel's
	// queue without a session until the dispatcher gives it one.
	Channel   string `json:"channel,omitempty"`
	Origin    string `json:"origin,omitempty"`    // luiz, main, schedule, event
	Continues string `json:"continues,omitempty"` // a session to continue, if still live
	Fresh     bool   `json:"fresh,omitempty"`     // wants a new session
	Route     string `json:"route,omitempty"`     // main's one-line reason for routing it
	Schedule  string `json:"schedule,omitempty"`  // the schedule (plan) whose run queued it
	// Plan, Run and Step: the task (plans.go) this message belongs to,
	// the run and the step it carries out. A message with a Plan and no
	// Run is part of the task's planning conversation.
	Plan     string     `json:"plan,omitempty"`
	Run      string     `json:"run,omitempty"`
	Step     string     `json:"step,omitempty"`
	Attempt  int        `json:"attempt,omitempty"`   // retries before this one
	RetryAt  *time.Time `json:"retry_at,omitempty"`  // not dispatched before then
	LimitMin int        `json:"limit_min,omitempty"` // wall-clock limit once running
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
	// Conversation: a turn of a live voice conversation, which end_call may end.
	Conversation bool `json:"conversation,omitempty"`
	// Ack: the acknowledgment said aloud for this voice turn (pacing.go),
	// pasted under the message when it came in time.
	Ack string `json:"ack,omitempty"`
	// Details appear below the reply on screen only.
	Details string `json:"details,omitempty"`
	// Spoken: the reply as read aloud, when it differs from Reply (the
	// written form the screen shows).
	Spoken string `json:"spoken,omitempty"`
	// Final is a structured session's exact last answer for the task (its
	// turn's last assistant text), whatever was spoken.
	Final     string           `json:"final,omitempty"`
	Incidents []WorkerIncident `json:"incidents,omitempty"` // API snapshots only

	sawBusy    bool      // the session was seen working on it
	resubmits  int       // times its submit key was pressed again
	lastSubmit time.Time // the last time it was
	// SubmitLost: its text reached a machine's session but the submit
	// key may not have; pressed once the machine answers again.
	SubmitLost bool      `json:"submit_lost,omitempty"`
	idleSince  time.Time // when the session went idle while it ran
	// ending: the main session ended the conversation on this turn
	// (end_call); the goodbye line is its reply.
	ending bool
	// HungUp persists the closing turn so a reconnected call can finish.
	HungUp bool `json:"hung_up,omitempty"`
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
	// Plan is the task (plans.go) an event is about.
	Plan string `json:"plan,omitempty"`
	// Data is structured detail some events carry (a permission's tool).
	Data map[string]any `json:"data,omitempty"`
	// Request is the action request an event is about (actions.go).
	Request string `json:"request,omitempty"`
}

// registry is what survives a restart.
type registry struct {
	Bugs []bugReport `json:"bugs,omitempty"`
	// Schema is the shape of registry.json (RegistrySchema, migrations).
	Schema   int        `json:"schema"`
	Sessions []*Session `json:"sessions"`
	Tasks    []*Task    `json:"tasks"`
	Seq      int64      `json:"seq"`
	Settings Settings   `json:"settings"`
	Profile  Profile    `json:"profile,omitempty"`
	Channels []*Channel `json:"channels,omitempty"`
	// Schedules is only read: schema 2 moved them into Plans.
	Schedules []*Schedule `json:"schedules,omitempty"`
	// Plans are the Tasks tab's tasks (plans.go), schedules included.
	Plans []*Plan `json:"plans,omitempty"`
	// Enrollments have already been approved and wait for a valid pair.
	Enrollments []*ActionRequest `json:"enrollments,omitempty"`
	// Requests are the main session's action requests waiting for Luiz.

	MainState *mainContinuity `json:"main_state,omitempty"`

	Requests []*ActionRequest           `json:"requests,omitempty"`
	Watchdog map[string]*workerWatchdog `json:"watchdog,omitempty"`

	// extras are the fields a newer binary wrote that this one does not
	// know; every save writes them back (fsutil.Extras).
	extras *fsutil.Extras
}

// RegistrySchema is the schema of registry.json this binary writes. A
// file with a lower one is migrated on load (registryMigrations); a file
// with a higher one, written by a newer binary, is refused unless the
// server is started with --force-schema.
const RegistrySchema = 2

// registryMigrations bring a registry from schema i to i+1: entry i runs
// on a file of schema i. They run in order, once each, on load; the file
// as it was is kept first as registry.json.schema-<old>.
//
// A migration that must see a field the Go types no longer have can read
// it from the raw file it is given.
var registryMigrations = []func(r *registry, raw []byte) error{
	// 0 -> 1: the shape from before schema numbers. Folds in the ad-hoc
	// fixes that ran on every load: sessions from before active_at
	// existed take their last update as their last activity.
	func(r *registry, raw []byte) error {
		for _, sess := range r.Sessions {
			if sess.ActiveAt.IsZero() {
				sess.ActiveAt = sess.Updated
			}
		}
		return nil
	},
	// 1 -> 2 (TN-502): schedules become tasks with a plan. Each keeps its
	// id, channel, timer or event, next and last run, failures, pause,
	// retries and time limit; its text is the plan's one step, written by
	// whoever made the schedule. Nothing else in the file changes.
	migrateSchedulesToPlans,
}

func loadRegistry(path string) (*registry, error) { return loadRegistryForce(path, false) }

// loadRegistryForce loads registry.json, falling back to its last good
// copy (fsutil.ReadStateFile), and migrates it to RegistrySchema. A file
// newer than this binary is refused unless force; forced, it keeps its
// schema number, so it is never taken for an older one.
func loadRegistryForce(path string, force bool) (*registry, error) {
	r := &registry{Schema: RegistrySchema}
	// Whether it parses is judged on JSON alone: a newer binary's file may
	// not fit this binary's types, and is not corrupt for that.
	data, err := fsutil.ReadStateFile(path, fsutil.ParseObject)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if r.Schema, err = fsutil.SchemaOf(data); err != nil { // 0: from before schema numbers
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if r.Schema > RegistrySchema && !force {
		return nil, fmt.Errorf("%s has schema %d, newer than this binary's %d: it was written by a newer switchboard. Run that one, or start with --force-schema to use it anyway (fields this binary does not know are kept)",
			path, r.Schema, RegistrySchema)
	}
	if err := json.Unmarshal(data, r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	r.extras = fsutil.CollectExtras(data, r)
	switch {
	case r.Schema > RegistrySchema:
		fmt.Fprintf(os.Stderr, "switchboard: %s has schema %d, newer than this binary's %d; used anyway (--force-schema)\n", path, r.Schema, RegistrySchema)
	case r.Schema < RegistrySchema:
		old := r.Schema
		snap := fmt.Sprintf("%s.schema-%d", path, old)
		if err := fsutil.WriteFileAtomic(snap, data); err != nil {
			return nil, fmt.Errorf("keeping %s before migrating it: %w", snap, err)
		}
		for v := old; v < RegistrySchema; v++ {
			if err := registryMigrations[v](r, data); err != nil {
				return nil, fmt.Errorf("%s: migrating schema %d to %d: %w", path, v, v+1, err)
			}
			r.Schema = v + 1
		}
		if err := r.save(path); err != nil {
			return nil, fmt.Errorf("%s: saving it migrated: %w", path, err)
		}
		fmt.Fprintf(os.Stderr, "switchboard: %s migrated from schema %d to %d (the old file is kept as %s)\n",
			path, old, RegistrySchema, filepath.Base(snap))
	}
	return r, nil
}

func (r *registry) save(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if data, err = r.extras.Merge(data); err != nil {
		return err
	}
	return fsutil.WriteStateFile(path, data)
}

func newID(prefix string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func ensureDir(path string) error { return os.MkdirAll(filepath.Dir(path), 0o700) }

// migrateSchedulesToPlans is migration 1 -> 2.
func migrateSchedulesToPlans(r *registry, raw []byte) error {
	for _, sch := range r.Schedules {
		if sch == nil {
			continue
		}
		created := sch.Created
		if created.IsZero() {
			created = time.Now()
		}
		author := sch.CreatedBy
		if author == "" {
			author = AuthorLuiz
		}
		p := &Plan{ID: sch.ID, Channel: sch.Channel, Title: clip(oneLine(sch.Text), 60),
			Failures: sch.Failures, Paused: sch.Paused, PausedWhy: sch.PausedWhy,
			MaxRetries: sch.MaxRetries, LimitMin: sch.LimitMin, LastRun: sch.LastRun, LastTask: sch.LastTask,
			CreatedBy: sch.CreatedBy, Created: created, Updated: created}
		if p.Title == "" {
			p.Title = "(no text)"
		}
		switch {
		case sch.On != "":
			p.Trigger = Trigger{Kind: TrigEvent, Event: sch.On}
		default:
			p.Trigger = Trigger{Kind: TrigEvery, Every: sch.Every, NextRun: sch.NextRun}
		}
		p.addRev(&Revision{Author: author, Op: RevCreate, Why: "made from schedule " + sch.ID,
			TitleAfter: p.Title, TriggerAfter: ptrTo(p.Trigger)}, created)
		if strings.TrimSpace(sch.Text) != "" {
			p.StepSeq = 1
			st := &Step{ID: "s1", Text: sch.Text, Author: author, Rev: 2}
			p.addRev(&Revision{Author: author, Op: RevAdd, Step: "s1", After: st.clone()}, created)
			p.Steps = []*Step{st}
		}
		p.Updated = created
		r.Plans = append(r.Plans, p)
	}
	r.Schedules = nil
	// The messages schedules queued stay as they are: their Schedule is
	// their plan's id.
	return nil
}
