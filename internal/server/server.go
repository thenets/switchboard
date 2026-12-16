// Package server runs agent sessions, sends them work and collects answers.
//
// The flow for one message (see docs/contract.md):
//
//  1. Send queues a task for a session.
//  2. When the session's screen reads idle, the watcher pastes the text into
//     its terminal, marked [voice] (the first one carries the standing
//     instruction), and presses submit.
//  3. The agent answers by running `switchboard speak "<short line>"`, which
//     calls the server and finishes the task with that reply.
//  4. Every change is an Event: kept in events.jsonl and pushed to
//     subscribers (the CLI today, the main session later).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"switchboard/internal/agent"
	"switchboard/internal/asr"
	"switchboard/internal/auth"
	"switchboard/internal/diag"
	"switchboard/internal/host"
	"switchboard/internal/machines"
	"switchboard/internal/mcpconn"
	"switchboard/internal/native"
	"switchboard/internal/sshca"
	"switchboard/internal/tts"
)

// StandingInstruction goes in front of the first message a session gets.
// exe is the switchboard binary's absolute path: agents' shells often reset
// PATH from the user's profile, so a bare `switchboard` may not resolve.
func StandingInstruction(exe string) string {
	return `[voice] You are being driven by voice through Switchboard. Messages marked [voice] come from Luiz, who is listening, not reading.
When you finish handling each [voice] message, reply by running this shell command once, as your last step:
  ` + exe + ` speak "<one or two short sentences>"
Say only what a listener needs: the outcome, or the one question you need answered. Keep code, tables and long output on screen, never in the reply.
The same answer appears on screen and is read aloud. Write technical identifiers as they are written (26dce8a, sb/vita, src/app.ts).
A line [as heard: ...] under a message is the raw speech-to-text before automatic correction: go by the corrected message, and check the raw line only if something seems off.`
}

// maxResubmits is how many more times a lost submit key is pressed.
const maxResubmits = 4

// ExePlaceholder in a key file's command is replaced by the binary's path.
const ExePlaceholder = "{switchboard}"

// Host owns the terminals sessions run in (internal/host.Tmux).
type Host interface {
	Start(name, dir string, env map[string]string, argv []string, logPath string) error
	Status(name string) (exists, exited bool, exitCode string)
	Capture(name string) (string, error)
	Paste(name, text string) error
	Keys(name string, keys ...string) error
	Kill(name string) error
	AttachCommand(name string) []string
	Resize(name string, cols, rows int) error
	Restore(name string) error
	CaptureAll(name string, history int) (above, screen string, alt bool, err error)
	Type(name, text string) error
	Scroll(name string, lines int) error
}

// Config sets up a Server.
type Config struct {
	ChannelAssistant ChannelAssistant
	MainBugHints     bool
	RecoveryWindow   time.Duration   // zero defaults to 24h, negative disables
	ImagesChecked    <-chan struct{} // closed after startup Docker preparation and image pulls

	StateDir string                // registry.json, events.jsonl, sessions/<id>/terminal.log
	URL      string                // how sessions reach this server (SWITCHBOARD_URL)
	Exe      string                // absolute path of the switchboard binary, for `speak`
	Agents   map[string]*agent.Def // key files
	Host     Host
	// Sandbox runs agents whose key file has [container]; nil disables them.
	Sandbox Sandbox
	// MainJail is the Linux-only launcher. Main has its own checked network in
	// either Docker or Bubblewrap, independent of the worker's selected mode.
	MainJail MainJail
	// Updater is the self-updater (internal/update), behind GET /update
	// and the owner-only POST /update/apply (update.go); nil: no routes.
	Updater Updater
	// ForceSchema: use a registry.json whose schema is newer than this
	// binary's (serve --force-schema) instead of refusing to start.
	ForceSchema bool
	// AllowHost lets agents without [container] run directly on the Mac.
	// Off by default: development happens in containers.
	AllowHost bool
	Poll      time.Duration // screen check interval
	// IdleGrace is how long a session must sit idle, after working on a task,
	// before the task counts as finished without a spoken reply.
	IdleGrace time.Duration
	// PasteDelay is the pause between pasting text and pressing submit.
	PasteDelay time.Duration
	// ResubmitAfter: a delivered message that has not set the agent to work
	// by then gets its submit key pressed once more.
	ResubmitAfter time.Duration
	// Auth checks every API call's token; nil (tests only) lets all in.
	Auth *auth.Store
	SSH  *sshca.Store
	// Pin is the server's TLS key pin, and RemoteURLs where devices reach
	// it now (the listeners follow the interfaces): both go into pairing
	// codes. RemoteURLs may be nil.
	Pin        string
	RemoteURLs func() []string
	// RotateTLS replaces the server's TLS key and returns the new pin
	// (POST /tls/rotate, rotate.go); nil: the server cannot.
	RotateTLS func() (string, error)
	// Limits caps request bodies and sets per-request write deadlines
	// (limits.go); the zero value means DefaultLimits.
	Limits Limits
	// AgentEnv is extra environment for a host agent session (how its
	// `switchboard speak` reaches and authenticates to this server).
	AgentEnv func(session string) map[string]string
	// MainKeyFile is the Anthropic API key the main session uses (0600).
	MainKeyFile string
	// ConfigDir (~/.config/switchboard) is where a key file's relative
	// [container] api_key_file is looked for; "": only absolute ones count.
	ConfigDir string
	// SizeLease is how long a phone's terminal size holds without renewal.
	SizeLease time.Duration
	// ChannelsDir holds channels' clones (default ~/projects/.switchboard-channels).
	ChannelsDir string
	// FolderRoots are where GET /folders looks for project folders, one
	// level down (default ~/projects).
	FolderRoots []string
	// WorkerIdleStop closes idle workers, including channel sessions (default 24 hours).
	WorkerIdleStop time.Duration
	// Titler names sessions from their work (titles.go); nil: no titles.
	Titler Titler
	// ProjectRisk optionally rates held project actions for the owner.
	ProjectRisk ProjectRiskClassifier
	// Cleaner fixes speech-to-text mistakes in spoken messages
	// (cleanup.go); nil: they go on as heard. CleanupTimeout is its hard
	// budget (CleanupTimeout by default).
	Cleaner        Cleaner
	CleanupTimeout time.Duration
	// Farewell words the line said when Luiz says goodbye in a voice
	// conversation (goodbye.go); nil: a template does. GoodbyeTimeout is
	// its hard budget (GoodbyeTimeout by default).
	Farewell       Farewell
	GoodbyeTimeout time.Duration
	// Lines words the voice conversation's acknowledgments and progress
	// updates (pacing.go); nil: none are said. The timeouts and the update
	// rule's times default to AckTimeout, ProgressTimeout, ProgressQuiet
	// and ProgressGap.
	Lines           LineModel
	AckTimeout      time.Duration
	ProgressTimeout time.Duration
	ProgressQuiet   time.Duration
	ProgressGap     time.Duration
	// Machines are the remote machines sessions may run on (machines.go,
	// docs/machines.md); nil: this server only.
	Machines MachineHub
	// MCP enables owner-managed remote tool connections.
	MCP                 bool
	MCPOAuthRedirect    string
	MCPOAuthMetadataURL string
	MCPWorkerURL        string
	MCPPrivateHosts     []string
	// VocabDebounce is the quiet time before a project's word list is
	// rebuilt (vocab.go; VocabDebounce by default).
	VocabDebounce time.Duration
}

// Sandbox runs agent sessions in isolated containers (internal/host.Sandbox).
type Sandbox interface {
	Prepare() error
	CheckImage(image string) error
	CheckProjectDir(dir string) error
	CheckRoom() error
	Command(r host.RunSpec) []string
	ServerURL() string
	Remove(name string) error
}

type MainJail interface {
	Select(image, pin string) (string, error)
	Command(backend, pin string, spec host.RunSpec) []string
}

// Server holds the registry and drives sessions.
type Server struct {
	assistantTail                 map[string]chan struct{} // ordered independently of each channel's harness
	startMu                       sync.Mutex               // serialize user starts with automatic replacements
	recovering                    bool                     // protected by mu
	channelRecoverySandboxRetryAt time.Time                // protected by mu
	mainRecoveryRetryAt           time.Time                // protected by mu
	mainRecoveryDelay             time.Duration
	cfg                           Config
	mu                            sync.Mutex
	// routes is every pattern Handler registered (Routes).
	routes []string
	// pinMu guards cfg.Pin, which a rotation changes (rotate.go).
	pinMu sync.Mutex
	reg   *registry
	subs  map[chan Event]struct{}
	// dirty marks a registry change that emitted no event.
	dirty             bool
	mainReplayChecked bool // reconciled retained Main reply receipts in this process
	// Save watchdog evidence before advancing the native journal's raw cursor.
	watchdogDirty  bool
	watchdogEvents []Event // publish these only after the incident is durable

	// Terminal sizes leased by a phone (size.go). resizeMu serialises the
	// leases and the tmux calls; take it before mu, never inside it.
	resizeMu  sync.Mutex
	sizes     map[string]*termSize // by session id
	resizedAt map[string]time.Time // by session id, under mu

	chanMu     sync.Mutex        // one channel create or delete at a time; before mu
	chanStatus map[string]string // last channel.status sent, by channel id, under mu
	titling    map[string]bool   // sessions with a title check in flight, under mu
	lastScreen map[string]string // a machine session's last screen, shown while it's stale; under mu
	launches   sync.WaitGroup    // the dispatcher's launches in flight
	// Structured sessions' journals and adapters (structured.go), under mu.
	journals map[string]*native.Journal
	folders  map[string]native.Adapter
	// diag keeps voice diagnostics, the app's (POST /diag) and the
	// server's own (diag.go, docs/diagnostics.md).
	diag *diag.Store
	// life: version, health and the graceful stop (lifecycle.go).
	life lifecycle
	asr  *asr.Service
	tts  *tts.Service
	// nextPrune: when the watcher loop prunes next (retention.go), under mu.
	nextPrune time.Time
	// Voice pacing (pacing.go), under mu: the open jobs, the
	// acknowledgments said by task, and each structured session's last
	// activity line. voices counts the lines being worded; clock is the
	// pacing's clock (nil: time.Now).
	jobs     []*voiceJob
	acks     map[string]string
	activity map[string]string
	voices   sync.WaitGroup
	clock    func() time.Time
	// voc: the recognizer's word lists (vocab.go, docs/vocab.md).
	voc *vocabState
	mcp *mcpServer
	// pendingEnds: end_calls read from the main session's outbox, said
	// at the end of the Tick (goodbye.go). Under mu.
	pendingEnds         []pendingEnd
	projectApprovals    map[string]*projectApproval
	projectGrants       map[string]projectGrant
	projectGoRunning    bool
	projectRiskInFlight int // under mu
}

// New loads the registry and reconciles it with the terminals that are
// really alive: sessions whose terminal is gone are marked lost, never guessed.
func New(cfg Config) (*Server, error) {
	if cfg.RecoveryWindow == 0 {
		cfg.RecoveryWindow = 24 * time.Hour
	}
	if cfg.Poll == 0 {
		cfg.Poll = time.Second
	}
	if cfg.IdleGrace == 0 {
		cfg.IdleGrace = 4 * time.Second
	}
	if cfg.PasteDelay == 0 {
		cfg.PasteDelay = 400 * time.Millisecond
	}
	if cfg.ResubmitAfter == 0 {
		cfg.ResubmitAfter = 6 * time.Second
	}
	if cfg.SizeLease == 0 {
		cfg.SizeLease = 10 * time.Second
	}
	if cfg.WorkerIdleStop == 0 {
		cfg.WorkerIdleStop = 24 * time.Hour
	}
	if cfg.Limits.SmallBody == 0 {
		cfg.Limits = DefaultLimits()
	}
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return nil, err
	}
	secureStateDir(cfg.StateDir)
	reg, err := loadRegistryForce(cfg.registryPath(), cfg.ForceSchema)
	if err != nil {
		return nil, fmt.Errorf("registry: %w", err)
	}
	s := &Server{cfg: cfg, reg: reg, subs: map[chan Event]struct{}{},
		sizes: map[string]*termSize{}, resizedAt: map[string]time.Time{}, chanStatus: map[string]string{}, titling: map[string]bool{}, lastScreen: map[string]string{},
		acks: map[string]string{}, activity: map[string]string{},
		journals: map[string]*native.Journal{}, folders: map[string]native.Adapter{},
		diag:             diag.NewStore(filepath.Join(cfg.StateDir, "diag")),
		projectApprovals: map[string]*projectApproval{}, projectGrants: map[string]projectGrant{}}
	if cfg.MCP {
		broker, err := mcpconn.New(cfg.StateDir, mcpconn.Options{PrivateHosts: cfg.MCPPrivateHosts})
		if err != nil {
			return nil, fmt.Errorf("MCP connections: %w", err)
		}
		oauth, err := newMCPOAuth(cfg.StateDir, cfg.MCPOAuthRedirect, cfg.MCPOAuthMetadataURL)
		if err != nil {
			return nil, fmt.Errorf("MCP OAuth: %w", err)
		}
		s.mcp = &mcpServer{broker: broker, oauth: oauth, calls: make(map[string]*mcpInvocation)}
	}
	if err := s.initVocab(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.announceRecoveriesLocked()
	s.migrateIsolationFailuresLocked()
	s.recoverProjectTasksLocked()
	for _, t := range reg.Tasks {
		if t.Delegation != nil && t.open() && t.Delegation.State == "submitting" {
			t.DeliveryUncertain = true
			s.finishLocked(t, TaskLost, "", "Delivery uncertain after restart. Inspect the worker transcript before requesting more work.")
		} else if t.Delegation != nil && t.open() && t.Delegation.State != "delivered" {
			s.supersedeLocked(t, "Switchboard restarted. Review the assignment again.")
		} else if t.Assistant && t.open() {
			s.finishLocked(t, TaskFailed, "", "Switchboard restarted. Check any changes before retrying.")
		}
	}
	for _, sess := range reg.Sessions {
		if sess.live() && sess.Launching {
			// The dispatcher was starting it when the server went away: it
			// may have a terminal or a container, half made. Both go; its
			// task goes back to the channel's queue.
			_ = s.hostFor(sess).Kill(sess.Terminal)
			if def := cfg.Agents[sess.Agent]; def != nil && def.Container != nil && cfg.Sandbox != nil {
				_ = cfg.Sandbox.Remove(sess.Terminal)
			}
			sess.Launching = false
			sess.RecoveryAttempted = true // return its work to the ordinary queue
			s.endSession(sess, SessLost, "", TaskLost, "the server restarted while it started")
		}
	}
	for _, sess := range reg.Sessions {
		if s.quarantineLegacyMainLocked(sess) {
			continue
		}
		if !sess.live() || sess.PendingStart || sess.Mode == ModeProject { // no terminal to reconcile
			continue
		}
		if sess.Machine != "" {
			sess.LostPrompt = sess.LostPrompt || sess.Status == SessWaiting
			// Stale until its machine is attached again; the resync then
			// says how it is (machines.go). Never lost for being away.
			sess.Status, sess.Prompt, sess.PromptTxt = SessStarting, "", ""
			continue
		}
		exists, exited, code := cfg.Host.Status(sess.Terminal)
		switch {
		case !exists:
			s.endObservedSession(sess, SessLost, "", TaskLost, "terminal gone while the server was away")
		case exited:
			s.endObservedSession(sess, SessExited, code, TaskFailed, "agent exited while the server was away")
		default:
			// A phone's size lease died with the old server.
			_ = cfg.Host.Restore(sess.Terminal)
			// Re-read everything from the screen; a pending prompt is asked again.
			sess.Status, sess.Prompt, sess.PromptTxt = SessStarting, "", ""
			if sess.structured() {
				s.restoreStructuredLocked(sess) // from its journal instead
				if s.upgradeHostChannelLocked(sess) {
					continue
				}
			}
			s.emit(Event{Type: "session.reattached", Session: sess.ID})
		}
	}
	// A main may already have been replaced manually before this upgrade.
	for _, sess := range reg.Sessions {
		if def := cfg.Agents[sess.Agent]; def != nil && def.IsMain() && sess.live() {
			s.linkMainLocked(sess)
			if sess.MainBackend == "" && sess.Container != "" {
				sess.MainBackend = host.MainDocker
			}
			if sess.MainBackend != "" {
				s.recordMainBackend(sess.MainBackend, nil)
			}
		}
	}
	s.truncateMachineLogsLocked()
	s.repipeLocked()
	for _, ch := range reg.Channels { // the status as it stands is no news
		st, sum := s.channelStatusLocked(ch)
		s.chanStatus[ch.ID] = st + "\x00" + sum
	}
	s.saveLocked()
	s.asr = asr.New(os.Getenv("SWITCHBOARD_ASR_WORKER"))
	s.tts = tts.New(os.Getenv("SWITCHBOARD_TTS_WORKER"))
	return s, nil
}

func (c Config) registryPath() string { return filepath.Join(c.StateDir, "registry.json") }
func (c Config) eventsPath() string   { return filepath.Join(c.StateDir, "events.jsonl") }

// ---- public operations (called by the API) ----

// Who may start workers without asking Luiz first.
const (
	StartAsk  = "ask"  // the main session's starts wait for Luiz's approval
	StartFree = "free" // the main session starts workers on its own
)

// Settings are Luiz's switches, kept in the registry.
type Settings struct {
	MainStartsWorkers string `json:"main_starts_workers"` // StartAsk (default) or StartFree
	// SessionPolicy: which session a channel task gets (PolicyAuto default).
	SessionPolicy string `json:"session_policy"`
	// VoiceCleanup: spoken messages go through the cleanup (cleanup.go)
	// first. On unless set false; always set in what Settings returns.
	VoiceCleanup *bool `json:"voice_cleanup,omitempty"`
	// VoicePacing: a voice conversation gets acknowledgments, progress
	// updates and status answers (pacing.go). On unless set false.
	VoicePacing *bool `json:"voice_pacing,omitempty"`
	// StructuredSessions: new sessions of agents with a [structured] key
	// file table run structured (structured.go). On unless set false.
	StructuredSessions *bool `json:"structured_sessions,omitempty"`
	// Isolation controls new workers on this server only. Defaults to container.
	Isolation string `json:"isolation,omitempty"`
	// DefaultHarness: the agent a new session on this server runs when
	// nobody names one (docs/harnesses.md); agent.DefaultHarness unless
	// set. Always set in what Settings returns.
	DefaultHarness string `json:"default_harness,omitempty"`
	// Retention (retention.go, docs/production.md step 3): ended sessions
	// are removed RetentionDays after they ended (0 keeps them); the caps
	// are in MB. Always set in what Settings returns.
	RetentionDays  *int `json:"retention_days,omitempty"`
	TerminalLogMB  *int `json:"terminal_log_mb,omitempty"`
	EventsMB       *int `json:"events_mb,omitempty"`
	TasksArchiveMB *int `json:"tasks_archive_mb,omitempty"`
}

// Settings returns the current settings.
func (s *Server) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settingsLocked()
}

func (s *Server) settingsLocked() Settings {
	st := s.reg.Settings
	if st.MainStartsWorkers != StartFree {
		st.MainStartsWorkers = StartAsk
	}
	if st.SessionPolicy != PolicyContinue && st.SessionPolicy != PolicyNew {
		st.SessionPolicy = PolicyAuto
	}
	on := st.VoiceCleanup == nil || *st.VoiceCleanup
	st.VoiceCleanup = &on
	pacing := st.VoicePacing == nil || *st.VoicePacing
	st.VoicePacing = &pacing
	structured := st.StructuredSessions == nil || *st.StructuredSessions
	st.StructuredSessions = &structured
	if st.Isolation != isolationHost {
		st.Isolation = isolationContainer
	}
	if st.DefaultHarness == "" {
		st.DefaultHarness = s.fallbackHarness()
	}
	st.fillRetention()
	return st
}

// SetSettings changes the settings (owner only, in the API). A field left
// empty keeps its value.
func (s *Server) SetSettings(in Settings) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.settingsLocked()
	if in.MainStartsWorkers != "" {
		if in.MainStartsWorkers != StartAsk && in.MainStartsWorkers != StartFree {
			return Settings{}, fmt.Errorf("main_starts_workers must be %q or %q", StartAsk, StartFree)
		}
		st.MainStartsWorkers = in.MainStartsWorkers
	}
	if in.SessionPolicy != "" {
		if in.SessionPolicy != PolicyAuto && in.SessionPolicy != PolicyContinue && in.SessionPolicy != PolicyNew {
			return Settings{}, fmt.Errorf("session_policy must be %q, %q or %q", PolicyAuto, PolicyContinue, PolicyNew)
		}
		st.SessionPolicy = in.SessionPolicy
	}
	if in.VoiceCleanup != nil {
		on := *in.VoiceCleanup
		st.VoiceCleanup = &on
	}
	if in.StructuredSessions != nil {
		on := *in.StructuredSessions
		st.StructuredSessions = &on
	}
	if in.Isolation != "" {
		if in.Isolation != isolationContainer && in.Isolation != isolationHost {
			return Settings{}, errors.New("isolation must be container or host")
		}
		st.Isolation = in.Isolation
	}
	if in.DefaultHarness != "" {
		name, err := s.resolveHarness(in.DefaultHarness)
		if err != nil {
			return Settings{}, err
		}
		st.DefaultHarness = name
	}
	if in.VoicePacing != nil {
		on := *in.VoicePacing
		st.VoicePacing = &on
	}
	if err := st.setRetention(in); err != nil {
		return Settings{}, err
	}
	s.reg.Settings = st
	cleanup := "on"
	if !*st.VoiceCleanup {
		cleanup = "off"
	}
	pacing := "on"
	if !*st.VoicePacing {
		pacing = "off"
	}
	s.emit(Event{Type: "settings", Text: "main_starts_workers=" + st.MainStartsWorkers + " session_policy=" + st.SessionPolicy + " voice_cleanup=" + cleanup + " voice_pacing=" + pacing + " default_harness=" + st.DefaultHarness + " isolation=" + st.Isolation + st.retentionText()})
	s.saveLocked()
	return st, nil
}

// StartSession starts an agent in a new terminal for caller. A worker the
// main session asks for waits for Luiz's approval unless the setting says
// otherwise; the main session itself is started by Luiz only.
func (s *Server) StartSession(agentName, dir, name string, caller auth.Caller) (Session, error) {
	return s.StartSessionOn(agentName, dir, name, "", caller)
}

// StartSessionOn is StartSession on a remote machine ("" = this server).
// agentName is the harness as named, in any spelling ("Claude Code"), or
// "" for the machine's default (docs/harnesses.md); a harness that isn't
// installed or signed in there is refused with the reason.
func (s *Server) StartSessionOn(agentName, dir, name, machine string, caller auth.Caller) (Session, error) {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	return s.startSessionOn(agentName, dir, name, machine, caller, nil)
}

func (s *Server) startSessionOn(agentName, dir, name, machine string, caller auth.Caller, old *Session) (Session, error) {
	if agentName == "project" && old == nil {
		return s.startProjectWorker(dir, name, machine, caller)
	}
	if isThisServer(machine) {
		machine = ""
	}
	mainWorker := caller.Role == auth.Main && old == nil && machine == ""
	var picked string
	var err error
	if mainWorker || caller.Role != auth.Main && (old == nil || old.StartedBy != OriginMain) {
		picked, err = s.pickHarness(agentName, machine)
	}
	mainWorker = mainWorker && known(picked) && err == nil
	requested := picked
	if mainWorker {
		picked = "codex"
	}
	if !mainWorker && (caller.Role == auth.Main || old != nil && old.StartedBy == OriginMain) {
		s.mu.Lock()
		err := s.auditBlockedMainWorkerLocked(caller.Device)
		s.mu.Unlock()
		if err != nil {
			return Session{}, err
		}
		if caller.Role == auth.Main && machine != "" {
			return Session{}, fmt.Errorf("Main coding assignments require the local Mac. %s", brokerHint)
		}
		return Session{}, guardedTextError()
	}
	if err != nil {
		return Session{}, err
	}
	agentName = picked
	def, ok := s.cfg.Agents[agentName]
	if !ok && !mainWorker {
		return Session{}, fmt.Errorf("unknown agent %q (have: %s)", agentName, strings.Join(agent.Names(s.cfg.Agents), ", "))
	}
	if machine != "" {
		if def.IsMain() {
			return Session{}, errors.New("the main session runs on this server only")
		}
		d, err := s.checkMachine(agentName, machine, dir)
		if err != nil {
			return Session{}, err
		}
		dir = d
	} else if !mainWorker && def.IsMain() {
		if caller.Role != auth.Owner {
			return Session{}, errors.New("only Luiz starts the main session")
		}
		dir = "" // it gets no project folder
	} else if !mainWorker {
		if err := s.checkHarnessReady(agentName, "", old != nil && old.plainTerminal()); err != nil {
			return Session{}, err
		}
		if err := s.checkWorker(def, "", dir); err != nil {
			return Session{}, err
		}
	}
	if machine != "" {
		if err := s.checkHarnessReady(agentName, machine, false); err != nil {
			return Session{}, err
		}
	}

	s.mu.Lock()
	if mainWorker {
		dir, err = s.restrictedMainProjectLocked(dir, def)
		if err != nil {
			auditErr := s.auditBlockedMainWorkerLocked(caller.Device)
			s.mu.Unlock()
			if auditErr != nil {
				return Session{}, auditErr
			}
			return Session{}, err
		}
	}
	for _, o := range s.reg.Sessions {
		if !o.live() {
			continue
		}
		if name != "" && o.Name == name {
			s.mu.Unlock()
			return Session{}, fmt.Errorf("a live session is already named %q (%s)", name, o.ID)
		}
		if def.IsMain() && s.cfg.Agents[o.Agent] != nil && s.cfg.Agents[o.Agent].IsMain() {
			s.mu.Unlock()
			return Session{}, fmt.Errorf("the main session is already running (%s)", o.ID)
		}
	}
	id := newID("s")
	sess := &Session{
		ID: id, Name: name, Agent: agentName, Dir: dir, Machine: machine,
		Terminal: "sb-" + id,
		Log:      filepath.Join(s.cfg.StateDir, "sessions", id, "terminal.log"),
		Status:   SessStarting, Created: time.Now(), Updated: time.Now(), ActiveAt: time.Now(),
	}
	if def.IsMain() {
		sess.Dir = filepath.Dir(sess.Log)
	}
	if mainWorker {
		sess.StartedBy, sess.Mode, sess.Harness, sess.ChannelRestricted = OriginMain, ModeStructured, "codex", true
		if s.settingsLocked().MainStartsWorkers == StartAsk || requested != agentName {
			defer s.mu.Unlock()
			return s.requestMainWorkerStartLocked(sess, requested)
		}
	}

	s.mu.Unlock()
	if old != nil {
		if err := restoreLaunch(sess, old, def); err != nil {
			return Session{}, err
		}
	}
	if err := s.launch(sess, def); err != nil {
		return Session{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old != nil {
		if prior, err := s.findLocked(old.ID); err == nil {
			prior.ReplacedBy, prior.ModeNote = sess.ID, old.ModeNote
			s.emit(Event{Type: "session.replaced", Session: prior.ID, Text: sess.ID})
		}
	} else if def.IsMain() {
		s.linkMainLocked(sess)
	}
	s.reg.Sessions = append(s.reg.Sessions, sess)
	s.started(sess)
	s.saveLocked()
	return *sess, nil
}

// checkWorker refuses a worker that could not start, before anyone is asked.
func (s *Server) checkWorker(def *agent.Def, machine, dir string) error {
	if err := s.checkPlace(def, machine, dir); err != nil {
		return err
	}
	if machine != "" {
		return nil // no containers on machines
	}
	return s.checkRoom(def)
}

// checkRoom refuses a container worker while the Docker VM is short of
// memory (errNoRoom: a channel task waits and tries again).
func (s *Server) checkRoom(def *agent.Def) error {
	if def.Container == nil || s.cfg.Sandbox == nil || s.hostWorker(def) {
		return nil
	}
	if err := s.cfg.Sandbox.CheckRoom(); err != nil {
		return fmt.Errorf("%w: %w", errNoRoom, err)
	}
	return nil
}

// checkPlace refuses a worker whose folder, sandbox or image is wrong.
func (s *Server) checkPlace(def *agent.Def, machine, dir string) error {
	if machine != "" {
		_, err := s.checkMachine(def.Name, machine, dir)
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() || !filepath.IsAbs(dir) {
		return fmt.Errorf("dir must be an existing absolute directory: %q", dir)
	}
	if s.hostWorker(def) {
		return nil
	}
	if def.Container == nil && !s.cfg.AllowHost {
		return fmt.Errorf("agent %q runs directly on this Mac, not in a container; start the server with --allow-host-agents to allow it", def.Name)
	}
	if def.Container != nil {
		if s.cfg.Sandbox == nil {
			return fmt.Errorf("agent %q is configured for containers and needs a ready Docker container sandbox", def.Name)
		}
		if docker, ok := s.cfg.Sandbox.(host.Sandbox); ok && docker.Linux {
			if err := docker.Prepare(); err != nil {
				return fmt.Errorf("%w: %w", errSandboxUnavailable, err)
			}
		}
		if err := s.cfg.Sandbox.CheckProjectDir(dir); err != nil {
			return err
		}
		if err := s.cfg.Sandbox.CheckImage(def.Container.Image); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) started(sess *Session) {
	where := sess.Agent + " in " + sess.Dir
	if sess.Machine != "" {
		where = sess.Agent + " on " + sess.Machine + " in " + sess.Dir
	}
	if sess.MainBackend != "" {
		where += " (" + sess.MainBackend + ")"
		slog.Info("Main backend selected", "backend", sess.MainBackend, "session", sess.ID)
	} else if sess.Container != "" {
		where += " (container " + sess.Container + ")"
	}
	s.emit(Event{Type: "session.started", Session: sess.ID, Text: where})
	if sess.Mode != "" {
		s.emit(Event{Type: "session.mode", Session: sess.ID, Status: sess.Mode, Text: sess.ModeNote})
	}
}

// launch opens the session's terminal. It fills in the session's container,
// outbox and token fields; the caller registers it.
func (s *Server) launch(sess *Session, def *agent.Def) error {
	if sess.StartedBy == OriginMain {
		return s.launchRestrictedMainWorker(sess, def)
	}
	if sess.Machine != "" {
		return s.launchOnMachine(sess, def)
	}
	onHost := s.hostWorker(def)
	container := def.Container != nil && !onHost
	mainJail := def.IsMain() && s.cfg.MainJail != nil
	if container && !mainJail {
		if s.cfg.Sandbox == nil {
			return fmt.Errorf("agent %q is configured for containers and needs a ready Docker container sandbox", def.Name)
		}
		// Isolation may have changed since the preflight check.
		if !def.IsMain() {
			if err := s.cfg.Sandbox.CheckProjectDir(sess.Dir); err != nil {
				return err
			}
		}
		if err := s.cfg.Sandbox.CheckImage(def.Container.Image); err != nil {
			return err
		}
		// Every time: a restart of the Docker VM drops the firewall rules.
		if err := s.cfg.Sandbox.Prepare(); err != nil {
			return fmt.Errorf("%w: %w", errSandboxUnavailable, err)
		}
	}
	if err := ensureDir(sess.Log); err != nil {
		return err
	}
	id := sess.ID
	env := map[string]string{
		"SWITCHBOARD_SESSION": id,
		"SWITCHBOARD_URL":     s.cfg.URL,
	}
	if s.cfg.AgentEnv != nil {
		for k, v := range s.cfg.AgentEnv(id) {
			env[k] = v
		}
	}
	if !container {
		s.setHostEnv(env)
	}
	s.chooseLaunchMode(sess, def, onHost)
	if sess.ChannelRestricted && (!onHost || !sess.structured()) {
		return errChannelIsolation
	}
	if onHost && sess.structured() {
		return s.launchHostWorker(sess, def, env)
	}
	exe := s.cfg.Exe
	if container {
		exe = "switchboard" // the image's own, which writes to the outbox
	}
	argv := make([]string, len(def.Command))
	for i, a := range def.Command {
		argv[i] = strings.ReplaceAll(a, ExePlaceholder, exe)
	}
	var undoHistory func() error
	cwd := sess.Dir
	if container {
		// The agent replies by writing to its outbox. A worker gets no
		// address for the server, and its network could not reach it anyway.
		if !mainJail {
			sess.Container = sess.Terminal
		}
		sess.Outbox = filepath.Join(filepath.Dir(sess.Log), "outbox")
		if err := os.MkdirAll(sess.Outbox, 0o700); err != nil {
			return err
		}
		if sess.structured() {
			// The relay (uid 1000 in the container) creates raw.jsonl here
			// and reads the server's in.jsonl.
			_ = os.WriteFile(filepath.Join(sess.Outbox, "in.jsonl"), nil, 0o644)
		}
		spec := host.RunSpec{Name: sess.Terminal, Image: def.Container.Image, ProjectDir: sess.Dir,
			OutboxDir: sess.Outbox, Env: map[string]string{"SWITCHBOARD_SESSION": id}, Cmd: argv}
		if def.IsMain() {
			if model := def.Container.MainModel; model != "" {
				spec.Env["SWITCHBOARD_MAIN_MODEL"] = model
			}
			pin := s.pin()
			control := host.MainControlURL
			backend := host.MainDocker
			if mainJail {
				var err error
				backend, err = s.cfg.MainJail.Select(spec.Image, pin)
				if err != nil {
					s.recordMainBackend("", err)
					return fmt.Errorf("%w: %w", errSandboxUnavailable, err)
				}
				if backend == host.MainDocker {
					sess.Container = sess.Terminal
				}
			} else {
				control = s.cfg.Sandbox.ServerURL()
			}
			if err := s.mainSpec(sess, &spec, control, pin); err != nil {
				return err
			}
			sess.MainBackend = backend
			if mainJail {
				argv = s.cfg.MainJail.Command(backend, pin, spec)
			}
		} else if def.Name == "codex" {
			dir, err := filepath.EvalSymlinks(def.CodexDir(s.cfg.ConfigDir))
			if err != nil || !agent.CodexSignedIn(dir) {
				return fmt.Errorf("Codex CLI sign-in mount unavailable")
			}
			spec.Mounts = append(spec.Mounts, host.Mount{Host: dir, Container: "/home/node/.codex"})
		} else if key := s.apiKeyMount(def); key != "" {
			// The harness's API key file (docs/harnesses.md §4, option D):
			// read-only, never in argv or env; the image reads it itself.
			spec.Mounts = append(spec.Mounts,
				host.Mount{Host: key, Container: "/run/anthropic/api-key", ReadOnly: true})
		}
		if sess.structured() {
			var err error
			undoHistory, err = sess.mountHistory(&spec)
			if err != nil {
				return err
			}
			spec.Cmd = sess.relayArgs(relayCommand(def))
		}
		if !mainJail {
			argv = s.cfg.Sandbox.Command(spec)
		}
		env = map[string]string{}
	}
	if err := s.startTerminal(sess, cwd, env, argv); err != nil {
		if undoHistory != nil {
			if restoreErr := undoHistory(); restoreErr != nil {
				return fmt.Errorf("%w (restoring harness history: %v)", err, restoreErr)
			}
		}
		s.clearMainCredentials(sess)
		return err
	}
	if def.IsMain() {
		s.recordMainBackend(sess.MainBackend, nil)
	}
	return nil
}

// mainSpec gives the main session what only it has: the control network,
// a main-role token for this session (revoked when it ends), and the
// Anthropic API key, both as read-only files, never in argv or env.
func (s *Server) mainSpec(sess *Session, spec *host.RunSpec, control, pin string) error {
	if s.cfg.Auth == nil || pin == "" {
		return errors.New("the main session needs the server's auth and TLS set up")
	}
	if st, err := os.Stat(s.cfg.MainKeyFile); err != nil || st.Size() == 0 {
		return fmt.Errorf("no Anthropic API key for the main session at %s", s.cfg.MainKeyFile)
	}
	secrets := filepath.Join(filepath.Dir(sess.Log), "secrets")
	if err := os.MkdirAll(secrets, 0o700); err != nil {
		return err
	}
	tok, dev, err := s.cfg.Auth.Issue("main session "+sess.ID, auth.Main)
	if err != nil {
		return err
	}
	sess.MainDevice = dev.ID
	data, _ := json.Marshal(map[string]string{"url": control, "pin": pin, "token": tok})
	if err := os.WriteFile(filepath.Join(secrets, "client.json"), data, 0o600); err != nil {
		s.clearMainCredentials(sess)
		return err
	}
	spec.ProjectDir = ""
	spec.Control = true
	spec.Mounts = append(spec.Mounts,
		host.Mount{Host: secrets, Container: "/run/switchboard", ReadOnly: true},
		host.Mount{Host: s.cfg.MainKeyFile, Container: "/run/anthropic/api-key", ReadOnly: true})
	spec.Env["XDG_CONFIG_HOME"] = "/run" // the CLI reads /run/switchboard/client.json
	if home, err := os.UserHomeDir(); err == nil {
		spec.Env["SWITCHBOARD_MAC_HOME"] = home // where project folders are, for its prompts
	}
	return nil
}

// Send queues a message for a session. The watcher delivers it when the
// session is idle.
func (s *Server) Send(ref, text string) (Task, error) {
	return s.send(ref, text, nil, OriginLuiz, auth.Caller{})
}

// SendFrom records provenance in the same transaction as enqueueing.
func (s *Server) SendFrom(ref, text, origin string) (Task, error) {
	return s.send(ref, text, nil, origin, auth.Caller{})
}

// SendSpoken is Send for words Luiz said: the cleanup fixes misheard words
// first (cleanup.go), outside the lock, and the task keeps what was heard.
func (s *Server) SendSpoken(ref, text string) (Task, error) {
	return s.sendSpoken(ref, text, false, false)
}

// SendConversation is SendSpoken for a turn of a voice conversation (the
// app's voice mode): there, a short goodbye to the main session ends it
// (goodbye.go).
func (s *Server) SendConversation(ref, text string) (Task, error) {
	return s.sendSpoken(ref, text, true, false)
}

// SendInterrupting is SendConversation for the turn Luiz began by talking
// over a spoken reply (the app's barge-in): the phone read no reply to his
// earlier messages after that, so the task is marked Interrupted and its
// paste says so (pasteText).
func (s *Server) SendInterrupting(ref, text string) (Task, error) {
	return s.sendSpoken(ref, text, true, true)
}

func (s *Server) sendSpoken(ref, text string, conversation, interrupted bool, callers ...auth.Caller) (Task, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Task{}, errors.New("empty message")
	}
	var caller auth.Caller
	if len(callers) > 0 {
		caller = callers[0]
	}
	channelSocial := false
	s.mu.Lock()
	if target, err := s.messageTargetLocked(ref); err == nil {
		ref = target.ID
		if target.Channel != "" && s.cfg.ChannelAssistant != nil {
			ack, _ := channelAcknowledgment(text)
			channelSocial = ack != ""
		}
	}
	s.mu.Unlock()
	// A short spoken "allow" to the main session answers what waits for
	// Luiz instead (stop.go): decided from his words, before any model.
	// It comes first: when its rule matches, it wins.
	if t, consumed := s.voiceApproval(ref, text); consumed {
		s.dlog("srv.voice.approval", map[string]any{"session": ref, "task": t.ID})
		return t, nil
	}
	if channelSocial {
		return s.send(ref, text, &spoken{raw: text, interrupted: interrupted, conversation: conversation}, OriginLuiz, caller)
	}
	// A short goodbye in a conversation ends it, with a line about what
	// is still going on (goodbye.go). Also from his words alone.
	ackID := ""
	if conversation {
		t, consumed := s.voiceGoodbye(ref, text)
		s.dlog("srv.voice.goodbye", map[string]any{"session": ref, "task": t.ID, "goodbye": consumed})
		if consumed {
			return t, nil
		}
		// "How's it going?" while a job is open: answered from its latest
		// step (pacing.go).
		if t, consumed := s.voiceStatus(ref, text); consumed {
			return t, nil
		}
		// The acknowledgment starts now, in parallel with the cleanup and
		// the queueing; the task gets the id it was started for.
		ackID = s.startAck(ref, text)
	}
	// Known mishearings are swapped first (vocab.go), then the cleanup
	// looks at what is left.
	s.mu.Lock()
	key := s.vocabKeyLocked(ref, "")
	swapped := s.vocabSwapLocked(key, text)
	var in *CleanupInput
	if sess, err := s.findLocked(ref); err == nil && sess.live() && s.cleanupOnLocked() {
		in = s.cleanupInputLocked(swapped, sess.Channel, sess.ID)
	}
	s.mu.Unlock()
	cleaned := swapped
	if in != nil {
		cleaned = s.cleanVoice(in)
	}
	t, err := s.send(ref, cleaned, &spoken{raw: text, interrupted: interrupted, conversation: conversation, id: ackID}, OriginLuiz, caller)
	if err == nil {
		s.vocabSpoken(key, text, swapped, cleaned)
	}
	return t, err
}

func (s *Server) send(ref, text string, sp *spoken, origin string, caller auth.Caller) (Task, error) {
	if strings.TrimSpace(text) == "" {
		return Task{}, errors.New("empty message")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.messageTargetLocked(ref)
	if err != nil {
		return Task{}, err
	}
	if !sess.live() {
		return Task{}, fmt.Errorf("session %s is %s", sess.ID, sess.Status)
	}
	if sess.Channel != "" {
		// A channel's session takes work through its channel's queue, so a
		// message sent to it straight waits its turn like any other.
		ch, err := s.findChannelLocked(sess.Channel)
		if err != nil || ch.Archived {
			return Task{}, fmt.Errorf("session %s's channel is gone or archived", sess.ID)
		}
		t := &Task{ID: newID("t"), Channel: ch.ID, Text: text, Status: TaskQueued, Created: time.Now(),
			Origin: origin, Continues: sess.ID}
		sp.mark(t)
		if origin == OriginLuiz && s.cfg.ChannelAssistant != nil {
			if ch.Pending {
				return Task{}, errors.New("approve the channel before sending messages")
			}
			t.OwnerDevice = caller.Device
			s.startAssistantLocked(ch, t)
			return *t, nil
		}
		if origin == OriginMain {
			t.MainTurn, t.MainOp = caller.MainTurn, caller.MainOp
			if reviewed, err := s.reviewMainChannelLocked(ch, t); reviewed {
				return *t, err
			}
		}
		s.queueLocked(t)
		return *t, nil
	}
	id := newID("t")
	if sp != nil && sp.id != "" {
		id = sp.id
	}
	t := &Task{ID: id, Session: sess.ID, Text: text, Status: TaskQueued, Created: time.Now(), Ack: s.acks[id], Origin: origin, MainTurn: caller.MainTurn, MainOp: caller.MainOp, OwnerDevice: caller.Device}
	if origin == OriginMain {
		s.jobHandoffLocked(sess.ID, label(sess))
		if sess.restrictedMainWorker() && s.mainReviewEnabledLocked() {
			if err := s.proposeMainWorkerLocked(sess, t); err != nil {
				return Task{}, err
			}
			return *t, nil
		}
	}
	sp.mark(t)
	s.reg.Tasks = append(s.reg.Tasks, t)
	s.emit(Event{Type: "task.queued", Session: sess.ID, Task: t.ID, Status: t.Status, Text: text})
	s.saveLocked()
	return *t, nil
}

// Speak is the agent's reply: it finishes the session's running task.
func (s *Server) Speak(sessionID, text string) (string, error) {
	return s.SpeakWith(sessionID, text, "", false)
}

// Spoken is accepted for older senders. Speech is derived from Text and Details.
type Reply struct {
	Text, Spoken, Details string
	Later                 bool
}

// SpeakReply is the agent's reply in full.
func (s *Server) SpeakReply(sessionID string, r Reply) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(sessionID)
	if err != nil {
		return "", err
	}
	if r.Later {
		t := s.runningTaskLocked(sess.ID)
		s.laterLocked(sess, strings.TrimSpace(r.Text))
		s.saveLocked()
		if t == nil {
			return "", nil
		}
		return t.ID, nil
	}
	taskID := s.speakLocked(sess, r)
	s.saveLocked()
	return taskID, nil
}

// SpeakWith attaches screen-only details to the reply.
// With later, it records the main session's wait_for_result:
// nothing is said now, the result follows (pacing.go, laterLocked).
func (s *Server) SpeakWith(sessionID, text, details string, later bool) (string, error) {
	return s.SpeakReply(sessionID, Reply{Text: text, Details: details, Later: later})
}

// Live audio and task replay both use the displayed reply.
func (s *Server) speakLocked(sess *Session, r Reply) string {
	text := strings.TrimSpace(r.Text)
	t := s.runningTaskLocked(sess.ID)
	taskID := ""
	if t != nil {
		taskID = t.ID
	}
	if t == nil {
		// Said on its own (the main session reporting a worker's result):
		// kept as a conversation entry with no request.
		now := time.Now()
		t = &Task{ID: newID("t"), Session: sess.ID, Status: TaskRunning, Created: now, Started: &now}
		s.reg.Tasks = append(s.reg.Tasks, t)
	}
	running := t
	if taskID == "" {
		running = nil
	}
	taskID = t.ID
	if s.isMainLocked(sess.ID) {
		details, kind := splitBugMarker(r.Details)
		r.Details = details
		if kind != "" {
			s.recordBugLocked(kind, "Main", t, "", s.now(), 0)
		}
	}
	t.Details = strings.TrimSpace(r.Details)
	s.emit(Event{Type: "speak", Session: sess.ID, Task: taskID, Text: t.messageSpeech(text)})
	s.jobSpokeLocked(sess.ID, running) // a voice job's result (pacing.go)
	s.finishLocked(t, TaskDone, text, "")
	return taskID
}

// readOutboxLocked handles replies and tool calls from a local worker.
func (s *Server) readOutboxLocked(sess *Session) {
	if sess.Outbox == "" {
		return
	}
	f, err := os.Open(filepath.Join(sess.Outbox, "outbox.jsonl"))
	if err != nil {
		return
	}
	defer f.Close()
	buf := make([]byte, 64<<10) // at most this much per check
	n, _ := f.ReadAt(buf, sess.OutboxRead)
	data := buf[:n]
	end := strings.LastIndexByte(string(data), '\n')
	if end < 0 {
		return // no complete line yet
	}
	for _, line := range strings.Split(string(data[:end]), "\n") {
		// "text" and optional "details" form the reply. Legacy "spoken" is ignored.
		// {"later": true, "text": note} is wait_for_result;
		// {"heard_as": {"heard", "meant"}} is a mishearing it understood;
		// A channel's end_call also names the active voice turn (goodbye.go).
		var msg struct {
			Text    string
			Spoken  string
			Details string
			Later   bool
			// HeardAs: the main session's heard_as (vocab.go).
			HeardAs *struct{ Heard, Meant string } `json:"heard_as"`
			EndCall bool                           `json:"end_call"`
			Task    string                         `json:"task"`
			// PlanTool: a channel's tool call about a task (plantools.go).
			PlanTool *planToolReq      `json:"plan_tool"`
			MCPTool  *mcpWorkerRequest `json:"mcp_tool"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		switch {
		case msg.MCPTool != nil:
			s.mcpWorkerLocked(sess, *msg.MCPTool)
		case msg.PlanTool != nil:
			s.planToolLocked(sess, *msg.PlanTool)
		case msg.EndCall:
			if sess.Channel != "" {
				s.workerEndCallLocked(sess, msg.Task)
			} else {
				s.endCallLocked(sess)
			}
		case msg.HeardAs != nil:
			s.heardAsLocked(sess, msg.HeardAs.Heard, msg.HeardAs.Meant)
		case msg.Later:
			s.laterLocked(sess, strings.TrimSpace(msg.Text))
		case strings.TrimSpace(msg.Text) != "":
			s.speakLocked(sess, Reply{Text: msg.Text, Spoken: msg.Spoken, Details: msg.Details})
		}
	}
	sess.OutboxRead += int64(end + 1)
	s.dirty = true // persist the new read position
}

// Answer sends the Allow or Deny keys for the prompt the session waits on.
// It is only ever called on a human's request; nothing answers on its own.
func (s *Server) Answer(ref string, allow bool) (string, error) {
	return s.AnswerPrompt(ref, allow, "")
}

// AnswerPrompt answers only if the session waits on the named prompt
// ("start" for a start the main session asked for); "" answers any. A voice
// "approve" meant for a start can then never approve a later prompt.
// "stop" answers the main session's request to close the session
// (stop.go), and only "stop" does: a stop is never answered by accident.
func (s *Server) AnswerPrompt(ref string, allow bool, expect string) (string, error) {
	return s.answerPrompt(ref, allow, expect, "")
}

func (s *Server) answerPrompt(ref string, allow bool, expect, request string) (string, error) {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if s.quarantineLegacyMainLocked(sess) {
		s.saveLocked()
		s.mu.Unlock()
		return "", guardedTextError()
	}
	if request != "" {
		defer s.mu.Unlock()
		if expect != "" || !sess.structured() || sess.Status != SessWaiting || sess.PendingStart {
			return "", fmt.Errorf("permission is no longer waiting")
		}
		return s.answerStructuredLocked(sess, allow, request)
	}
	if expect == promptStop {
		defer s.mu.Unlock()
		return promptStop, s.answerStopLocked(sess, allow, false)
	}
	if sess.Status != SessWaiting {
		s.mu.Unlock()
		return "", fmt.Errorf("session %s is %s, nothing is waiting for an answer", sess.ID, sess.Status)
	}
	current := sess.Prompt
	if sess.PendingStart {
		current = "start"
	}
	if expect != "" && expect != current {
		s.mu.Unlock()
		return "", fmt.Errorf("session %s waits on %q, not %q", sess.ID, current, expect)
	}
	if sess.PendingStart {
		return "start", s.answerStartLocked(sess, allow) // unlocks
	}
	if sess.Mode == ModeProject {
		s.mu.Unlock()
		return "", errors.New("select the exact project action in Pending approvals")
	}
	if sess.structured() {
		defer s.mu.Unlock()
		return s.answerStructuredLocked(sess, allow, "")
	}
	p := s.cfg.Agents[sess.Agent].PromptByName(sess.Prompt)
	if p == nil {
		s.mu.Unlock()
		return "", fmt.Errorf("agent %s has no prompt %q", sess.Agent, sess.Prompt)
	}
	keys, verb := p.Deny, "deny"
	if allow {
		keys, verb = p.Allow, "allow"
	}
	terminal, promptName, h := sess.Terminal, sess.Prompt, s.hostFor(sess)
	// Re-read the screen before anything else is answered.
	sess.Status, sess.Prompt, sess.PromptTxt = SessStarting, "", ""
	s.watchdogOwnerInputLocked(sess)
	s.emit(Event{Type: "session.answered", Session: sess.ID, Status: verb, Text: promptName})
	s.saveLocked()
	s.mu.Unlock()
	return promptName, h.Keys(terminal, keys...)
}

// answerStartLocked approves or denies a start the main session asked for.
// It is called with s.mu held and releases it.
func (s *Server) answerStartLocked(sess *Session, allow bool) error {
	sess.PendingStart = false
	sess.Prompt, sess.PromptTxt = "", ""
	if !allow {
		s.endSession(sess, SessExited, "", TaskFailed, "Luiz denied the start")
		s.saveLocked()
		s.mu.Unlock()
		return nil
	}
	sess.Status = SessStarting
	s.emit(Event{Type: "session.answered", Session: sess.ID, Status: "allow", Text: "start"})
	if sess.Mode == ModeProject {
		defer s.mu.Unlock()
		if _, err := s.configuredProject(sess.Dir); err != nil {
			s.endSession(sess, SessExited, "", TaskFailed, err.Error())
			s.saveLocked()
			return err
		}
		sess.Status = SessIdle
		s.started(sess)
		s.saveLocked()
		return nil
	}
	if sess.StartedBy == OriginMain {
		return s.approveMainWorkerStartLocked(sess)
	}
	s.saveLocked()
	def := s.cfg.Agents[sess.Agent]
	s.mu.Unlock()

	err := s.checkWorker(def, sess.Machine, sess.Dir) // things may have changed while it waited
	if err == nil {
		err = s.launch(sess, def)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.endSession(sess, SessExited, "", TaskFailed, "could not start: "+err.Error())
	} else {
		s.started(sess)
	}
	s.saveLocked()
	return err
}

// Interrupt sends the agent's interrupt keys.
func (s *Server) Interrupt(ref string) error {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if sess.Mode == ModeProject {
		s.mu.Unlock()
		return errors.New("stop or cancel the specific project action")
	}
	if sess.structured() {
		defer s.mu.Unlock()
		return s.interruptStructuredLocked(sess)
	}
	terminal, keys, h := sess.Terminal, s.cfg.Agents[sess.Agent].Keys.Interrupt, s.hostFor(sess)
	s.watchdogOwnerInputLocked(sess)
	s.emit(Event{Type: "session.interrupted", Session: sess.ID})
	s.saveLocked()
	s.mu.Unlock()
	return h.Keys(terminal, keys...)
}

// Stop kills a session's terminal.
func (s *Server) Stop(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return err
	}
	if err := s.canStopProjectJobsLocked(sess.ID); err != nil {
		return err
	}
	if sess.live() {
		why := "session stopped"
		if sess.Channel != "" {
			why = noteStopped
		}
		s.killLocked(sess, TaskFailed, why)
	} else if s.recoverableLocked(sess) {
		// An explicit stop while waiting for Docker or a machine cancels recovery.
		sess.Status = SessExited
		s.watchdogCancelRecoveryLocked(sess)
		s.emit(Event{Type: "session.status", Session: sess.ID, Status: SessExited, Text: "recovery cancelled"})
	}
	s.saveLocked()
	return nil
}

// Screen returns what the session's terminal shows now.
func (s *Server) Screen(ref string) (string, error) {
	s.mu.Lock()
	sess, err := s.findLocked(ref)
	if err != nil {
		s.mu.Unlock()
		return "", err
	}
	if sess.Mode == ModeProject {
		s.mu.Unlock()
		return "", errors.New("the verified worker has no terminal")
	}
	terminal, h, machine, last := sess.Terminal, s.hostFor(sess), sess.Machine, s.lastScreen[sess.ID]
	s.mu.Unlock()
	if !s.machineOnline(machine) {
		return last, nil // stale: the last screen seen
	}
	return h.Capture(terminal)
}

// Attach returns the command a human runs to take over the terminal.
func (s *Server) Attach(ref string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return nil, err
	}
	if sess.Mode == ModeProject {
		return nil, errors.New("the verified worker has no terminal")
	}
	if sess.Machine != "" {
		return nil, machines.ErrNoAttach
	}
	return s.cfg.Host.AttachCommand(sess.Terminal), nil
}

// Sessions lists sessions, newest first.
func (s *Server) Sessions() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Session, 0, len(s.reg.Sessions))
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		c := *s.reg.Sessions[i]
		s.decorate(&c)
		out = append(out, c)
	}
	return out
}

// Session returns one session by id or name.
func (s *Server) Session(ref string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.findLocked(ref)
	if err != nil {
		return Session{}, err
	}
	c := *sess
	s.decorate(&c)
	return c, nil
}

// Tasks lists tasks, newest first, optionally for one session.
func (s *Server) Tasks(sessionRef string) ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	if sessionRef != "" {
		sess, err := s.findLocked(sessionRef)
		if err != nil {
			return nil, err
		}
		id = sess.ID
	}
	var out []Task
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		if t := s.reg.Tasks[i]; id == "" || t.Session == id {
			out = append(out, s.watchdogTaskLocked(t))
		}
	}
	return out, nil
}

// Task returns one task.
func (s *Server) Task(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.reg.Tasks {
		if t.ID == id {
			return s.watchdogTaskLocked(t), nil
		}
	}
	return Task{}, fmt.Errorf("no task %q", id)
}

// ResolveTask marks a task resolved (Luiz is done with it). It changes
// nothing else: a task still running goes on.
func (s *Server) ResolveTask(id string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.reg.Tasks {
		if t.ID == id {
			if !t.Resolved {
				t.Resolved = true
				s.emit(Event{Type: "task.resolved", Session: t.Session, Task: t.ID, Status: t.Status})
				s.saveLocked()
			}
			return *t, nil
		}
	}
	return Task{}, fmt.Errorf("no task %q", id)
}

// Subscribe returns a channel of new events. Call cancel when done.
func (s *Server) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

// ---- watcher ----

// Run watches every live session until ctx ends. It returns after the
// pass in flight, the stream pump and the dispatcher's launches are done,
// so a message being typed is never cut (Shutdown waits for it).
func (s *Server) Run(ctx context.Context) {
	tick := time.NewTicker(s.cfg.Poll)
	defer tick.Stop()
	s.life.running.Store(true)
	defer s.life.running.Store(false)
	defer s.StopVocab() // after the loops: nothing triggers a rebuild then
	go s.probeLoop(ctx) // health's slow checks (lifecycle.go)
	pumped := make(chan struct{})
	defer func() {
		<-pumped
		s.launches.Wait()
		s.voices.Wait()
	}()
	// Structured sessions' streams, read often: text arrives token by token.
	go func() {
		defer close(pumped)
		pump := time.NewTicker(150 * time.Millisecond)
		defer pump.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pump.C:
				s.Pump()
			}
		}
	}()
	for {
		s.Tick()
		s.tickedNow()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type dispatch struct {
	task, terminal, text string
	submit               []string
	host                 Host
	machine              string
	pasted               bool // the text reached the terminal
	primed               bool // the text carries the standing instruction
}

// Tick checks every live session once: reads its screen, updates statuses,
// finishes or delivers tasks.
func (s *Server) Tick() {
	s.expireSizes()
	s.maybePrune(time.Now())
	s.mu.Lock()
	now := time.Now()
	before := s.reg.Seq
	if len(s.reg.Bugs) > 0 && now.Sub(s.reg.Bugs[0].Last) > bugLifetime {
		s.pruneBugsLocked(now)
	}
	s.enrollmentsLocked()
	for _, sess := range s.reg.Sessions {
		s.quarantineLegacyMainLocked(sess)
	}
	s.plansLocked(now)
	s.expireProjectTasksLocked()
	s.dispatchStandaloneProjectJobsLocked(now)
	launches := s.dispatchLocked(now)
	if s.reg.Seq != before || s.dirty {
		s.saveLocked()
		s.dirty = false
	}
	var live []*Session
	for _, sess := range s.reg.Sessions {
		if sess.live() && !sess.PendingStart && !sess.Launching && sess.Mode != ModeProject {
			if !s.machineOnline(sess.Machine) {
				s.watchdogScreenUnavailableLocked(sess)
				s.markWaitingLocked(sess) // stale: its tasks wait, nothing is judged
				if s.dirty {
					s.saveLocked()
					s.dirty = false
				}
				continue
			}
			live = append(live, sess)
			if sess.Title == "" && sess.TitledAt == 0 {
				s.maybeTitleLocked(sess) // workers from before titles existed
			}
		}
	}
	s.mu.Unlock()
	for _, sess := range launches {
		s.launches.Add(1)
		go func() {
			defer s.launches.Done()
			s.launchChannel(sess)
		}()
	}

	var sends []dispatch
	for _, sess := range live {
		s.mu.Lock()
		h, terminal, machine := s.hostFor(sess), sess.Terminal, sess.Machine
		s.mu.Unlock()
		exists, exited, code := true, false, ""
		screen := ""
		if machine != "" {
			// Its end comes as a journal record (machines.go); a screen
			// that can't be read now (the machine just went) is no news.
			var err error
			if screen, err = h.Capture(terminal); err != nil {
				s.mu.Lock()
				if sess.live() && !sess.structured() {
					s.watchdogScreenUnavailableLocked(sess)
					if s.watchdogDirty {
						s.saveLocked()
					}
				}
				s.mu.Unlock()
				continue
			}
		} else {
			exists, exited, code = h.Status(terminal)
			if exists && !exited {
				screen, _ = h.Capture(terminal)
			}
		}
		s.mu.Lock()
		if machine != "" {
			s.lastScreen[sess.ID] = screen
		}
		before := s.reg.Seq
		switch {
		case !sess.live(): // stopped meanwhile
		case !exists:
			s.endObservedSession(sess, SessLost, "", TaskLost, "terminal disappeared")
		case exited:
			s.endObservedSession(sess, SessExited, code, TaskFailed, "agent exited")
		case sess.structured():
			s.readOutboxLocked(sess)
			s.pumpLocked(sess)
			s.watchdogPermissionsLocked(sess)
			s.observeStructuredLocked(sess)
			s.stopIdleWorkerLocked(sess)
		default:
			s.readOutboxLocked(sess)
			if d := s.observeLocked(sess, screen); d != nil {
				sends = append(sends, *d)
			}
		}
		if s.reg.Seq != before || s.dirty { // something changed
			s.saveLocked()
			s.dirty = false
		}
		s.mu.Unlock()
	}

	for _, d := range sends {
		var err error
		if d.text != "" {
			if po, ok := d.host.(interface {
				PasteOnce(name, key, text string) error
			}); ok && d.machine != "" {
				// Retried after a lost answer, it must not type the text twice.
				err = po.PasteOnce(d.terminal, d.task, d.text)
			} else {
				err = d.host.Paste(d.terminal, d.text)
			}
			if err == nil {
				d.pasted = true
				s.dlog("srv.pasted", map[string]any{"terminal": d.terminal, "task": d.task, "machine": d.machine, "len": len([]rune(d.text))})
				time.Sleep(s.cfg.PasteDelay)
			} else {
				s.dlog("srv.paste.fail", map[string]any{"terminal": d.terminal, "task": d.task, "err": err.Error()})
			}
		}
		if err == nil {
			err = d.host.Keys(d.terminal, d.submit...)
		}
		if err != nil {
			s.mu.Lock()
			if d.machine != "" && !d.pasted && d.text != "" && s.failExpiredLocked(s.findTaskLocked(d.task), d.machine, err) {
				if sess := s.machineSessionLocked(d.machine, d.terminal); sess != nil {
					if d.primed {
						sess.Primed = false
					}
					if sess.Status == SessBusy {
						sess.Status = SessIdle
					}
				}
				s.saveLocked()
				s.mu.Unlock()
				continue
			}
			if d.machine != "" && (errors.Is(err, machines.ErrUnreachable) || s.credentialError(d.machine) != nil) {
				// The machine went away mid-delivery: the task waits (§7).
				s.deliveryLostLocked(d, err)
				s.saveLocked()
				s.mu.Unlock()
				continue
			}
			for _, t := range s.reg.Tasks {
				if t.ID == d.task && t.open() {
					s.finishLocked(t, TaskFailed, "", "could not type into the terminal: "+err.Error())
				}
			}
			s.saveLocked()
			s.mu.Unlock()
		}
	}

	s.endCalls() // the main session's end_call, worded outside the lock (goodbye.go)

	s.mu.Lock()
	before = s.reg.Seq
	s.syncChannelStatusLocked()
	s.pruneRequestsLocked()
	s.expireProjectRequestsLocked()
	if s.reg.Seq != before {
		s.saveLocked()
	}
	s.mu.Unlock()
	s.scheduleRecovery()
	s.progressTick() // voice jobs' progress updates (pacing.go)
}

// observeLocked applies one screen reading to a session and its task, and
// returns a message to deliver if the session is ready for one.
func (s *Server) observeLocked(sess *Session, screen string) *dispatch {
	def := s.cfg.Agents[sess.Agent]
	// Just resized: the agent may be mid-redraw. Judge nothing for now.
	if time.Since(s.resizedAt[sess.ID]) < resizeSettle {
		s.watchdogScreenUnavailableLocked(sess)
		return nil
	}
	r := def.Classify(screen)
	s.watchdogTerminalLocked(sess, screen, r)
	if r.Prompt != nil {
		_, manual := watchdogTerminalPrompt(r, watchdogScreenLines(screen))
		if manual { // credential input uses the terminal, never the approval keys
			r = agent.Reading{State: agent.Busy}
		}
	}

	status := sess.Status
	switch r.State {
	case agent.Waiting:
		status = SessWaiting
	case agent.Busy:
		status = SessBusy
	case agent.Idle:
		status = SessIdle
	case agent.Starting:
		// Unrecognised screen: keep what we knew, unless we knew nothing.
	}
	if status != sess.Status || (r.Prompt != nil && r.Prompt.Name != sess.Prompt) {
		if status != SessStarting {
			sess.Recovering, sess.LostPrompt = false, false
		}
		sess.Status, sess.Updated, sess.ActiveAt = status, time.Now(), time.Now()
		sess.Prompt, sess.PromptTxt = "", ""
		if r.Prompt != nil {
			sess.Prompt, sess.PromptTxt = r.Prompt.Name, agent.Tail(screen, 15)
			if s.watchdogWorker(sess) {
				sess.PromptTxt = watchdogRedactTerminalPrompt(sess.PromptTxt)
			}
			s.emit(Event{Type: "session.prompt", Session: sess.ID, Status: r.Prompt.Name, Text: sess.PromptTxt})
		}
		s.emit(Event{Type: "session.status", Session: sess.ID, Status: status})
	}

	if t := s.runningTaskLocked(sess.ID); t != nil {
		want := TaskRunning
		if status == SessWaiting {
			want = TaskWaiting
		}
		if t.Status != want {
			t.Status = want
			s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: want})
		}
		if t.SubmitLost {
			// The machine went away between the text and the submit key.
			// The agent hasn't started: press it now that the machine
			// answers. Started (busy on screen): the key got there.
			t.SubmitLost = false
			if r.State != agent.Busy && r.State != agent.Waiting {
				t.lastSubmit = time.Now()
				s.emit(Event{Type: "task.resubmitted", Session: sess.ID, Task: t.ID})
				return &dispatch{task: t.ID, terminal: sess.Terminal, submit: def.Keys.Submit, host: s.hostFor(sess), machine: sess.Machine}
			}
		}
		switch status {
		case SessBusy, SessWaiting:
			t.sawBusy, t.idleSince = true, time.Time{}
		case SessIdle:
			// Agent finished its turn without calling speak.
			if t.idleSince.IsZero() {
				t.idleSince = time.Now()
			}
			// Never got to work: the submit key may have been lost (an agent
			// still settling after start ignores it for a while). Press it
			// again, a few times, spaced out.
			if !t.sawBusy && t.resubmits < maxResubmits && time.Since(t.lastSubmit) > s.cfg.ResubmitAfter {
				t.resubmits++
				t.lastSubmit = time.Now()
				s.emit(Event{Type: "task.resubmitted", Session: sess.ID, Task: t.ID})
				return &dispatch{task: t.ID, terminal: sess.Terminal, submit: def.Keys.Submit, host: s.hostFor(sess), machine: sess.Machine}
			}
			startedLongAgo := t.Started != nil && time.Since(*t.Started) > 20*time.Second
			gaveUp := t.resubmits >= maxResubmits
			// A turn the main session ended with end_call gets the goodbye
			// line as its reply (endCalls, goodbye.go).
			if (t.sawBusy || (startedLongAgo && gaveUp)) && time.Since(t.idleSince) >= s.cfg.IdleGrace && !t.ending {
				s.finishLocked(t, TaskDone, "", "finished without a spoken reply; see the screen")
			}
		}
		return nil
	}

	if status != SessIdle {
		return nil
	}
	for _, t := range s.reg.Tasks {
		if t.Session == sess.ID && t.Status == TaskQueued {
			if !s.guardTextTaskLocked(t, sess) {
				continue
			}
			now := time.Now()
			t.Status, t.Started, t.lastSubmit = TaskRunning, &now, now
			sess.ActiveAt = now
			text := s.channelInstructionsLocked(t) + s.mcpWorkerInstructionsLocked(sess) + s.planContextLocked(t) + channelEndCallInstruction(sess, t) + pasteText(t)
			if s.cfg.MainBugHints && def.IsMain() && sess.MainProtocol != mainStateVersion && t.Origin == OriginLuiz {
				text += mainBugInstruction
			}
			if def.IsMain() && sess.MainProtocol == mainStateVersion && t.Origin == OriginLuiz && t.OwnerDevice != "" {
				text = "[switchboard owner turn " + t.ID + "]\n" + text
			}
			primed := false
			if strings.HasPrefix(t.Note, "waiting for ") {
				t.Note = ""
			}
			if !sess.Primed && def.WantsStandingInstruction() {
				exe := s.cfg.Exe
				if sess.Container != "" {
					exe = "switchboard" // the image's own, which writes to the outbox
				}
				if sess.Machine != "" && s.cfg.Machines != nil {
					exe = s.cfg.Machines.Exe(sess.Machine) // sb-node there
				}
				text = StandingInstruction(exe) + "\n\n" + text
				sess.Primed = true
				primed = true
			}
			// Assume busy until the screen says otherwise, so the next queued
			// task is not delivered on top of this one.
			sess.Status = SessBusy
			if s.watchdogWorker(sess) && screen != "" {
				s.watchdogTerminalRunsLocked(sess, s.watchdogFor(sess), t, watchdogScreenLines(screen), false)
				sess.watchdogScreen = true
			}
			s.emit(Event{Type: "task.status", Session: sess.ID, Task: t.ID, Status: TaskRunning})
			return &dispatch{task: t.ID, terminal: sess.Terminal, text: text, submit: def.Keys.Submit, host: s.hostFor(sess), machine: sess.Machine, primed: primed}
		}
	}
	// Unknown or unreadable screens can retain an old idle status.
	if r.State == agent.Idle {
		s.stopIdleWorkerLocked(sess)
	}
	return nil
}

// Check after observation and dispatch, so fresh activity and queued work
// take precedence over the persisted idle time, including after a restart.
func (s *Server) stopIdleWorkerLocked(sess *Session) {
	if sess.Status != SessIdle || sess.Launching || sess.PendingStart || sess.Recovering ||
		sess.StopAsked != nil || sess.Prompt != "" || len(sess.Permissions) != 0 || len(sess.answering) != 0 {
		return
	}
	if def := s.cfg.Agents[sess.Agent]; def == nil || def.IsMain() {
		return
	}
	last := lastSessionActivity(sess)
	if last.IsZero() || s.now().Sub(last) <= s.cfg.WorkerIdleStop {
		return
	}
	for _, t := range s.reg.Tasks {
		if t.Session == sess.ID && t.open() {
			return
		}
	}
	if sess.structured() {
		j := s.journals[sess.ID]
		if j == nil {
			return
		}
		if state := j.State(); state.Busy || state.Running > 0 || state.Status == SessWaiting {
			return
		}
	}
	s.killLocked(sess, TaskFailed, fmt.Sprintf("idle for over %g hours", s.cfg.WorkerIdleStop.Hours()))
}

// ---- helpers (call with s.mu held) ----

func (s *Server) findLocked(ref string) (*Session, error) {
	for _, sess := range s.reg.Sessions {
		if sess.ID == ref {
			return sess, nil
		}
	}
	// By name: prefer the newest live one.
	for i := len(s.reg.Sessions) - 1; i >= 0; i-- {
		if sess := s.reg.Sessions[i]; ref != "" && sess.Name == ref {
			return sess, nil
		}
	}
	return nil, fmt.Errorf("no session %q", ref)
}

// runningTaskLocked identifies in-flight harness work. The project broker
// holds its own jobs even when they were addressed to an existing worker.
func (s *Server) runningTaskLocked(sessionID string) *Task {
	for _, t := range s.reg.Tasks {
		if (t.Delegation == nil || t.Delegation.State != "awaiting_approval") && t.ProjectJob == nil && t.ProjectScope == nil && t.Session == sessionID && (t.Status == TaskRunning || t.Status == TaskWaiting) {
			return t
		}
	}
	return nil
}

func (s *Server) finishLocked(t *Task, status, reply, note string) {
	if d := t.Delegation; d != nil && d.State != "superseded" {
		state := "failed"
		if status == TaskDone {
			state = "completed"
		}
		t.setDelegationState(state)
	}
	if t.ProjectScope != nil {
		for id, grant := range s.projectGrants {
			if grant.Task == t.ID {
				delete(s.projectGrants, id)
			}
		}
	}
	if t.ProjectJob != nil {
		t.ProjectJob.Content, t.ProjectJob.Before = nil, nil
		if status == TaskFailed || status == TaskLost {
			note = t.projectRewriteNote(note)
		}
	}
	now := time.Now()
	t.Status, t.Reply, t.Note, t.Ended = status, reply, note, &now
	s.taskBugLocked(t)
	text := reply
	if t.ProjectJob != nil {
		text = t.projectSummary()
	}
	if text == "" {
		text = note
	}
	s.recordMainResultLocked(t, s.reg.Seq+1)
	event := Event{Type: "task." + status, Session: t.Session, Task: t.ID, Status: status, Text: text}
	if t.HungUp || t.Assistant || t.Delegation != nil {
		event.Channel, event.Plan = t.Channel, t.Plan
	}
	s.emit(event)
	s.taskEndedLocked(t)
	s.watchdogTaskEndedLocked(t)
	if sess, err := s.findLocked(t.Session); err == nil {
		sess.ActiveAt = now
		if t.ProjectJob == nil && t.ProjectScope == nil {
			s.maybeTitleLocked(sess)
		}
	}
}

func (s *Server) clearMainCredentials(sess *Session) {
	if sess.MainDevice != "" && s.cfg.Auth != nil {
		_ = s.cfg.Auth.Revoke(sess.MainDevice)
		sess.MainDevice = ""
		_ = os.Remove(filepath.Join(filepath.Dir(sess.Log), "secrets", "client.json"))
	}
}

func (s *Server) endSession(sess *Session, status, code, taskStatus, why string) {
	if sess.Container != "" && !sess.containerRemoved && s.cfg.Sandbox != nil {
		_ = s.cfg.Sandbox.Remove(sess.Container) // never leave one running unwatched
	}
	s.clearMainCredentials(sess)
	if sess.structured() && (status == SessLost || sess.Recovering && code != "") {
		// The final batch may include ready, a permission request or a relay error.
		s.pumpLocked(sess)
	}
	if sess.Recovering && (status == SessLost || code != "" && code != "0") {
		if strings.HasPrefix(sess.ModeNote, "the structured stream ended: ") {
			why = sess.ModeNote
		}
		status, taskStatus = SessLost, TaskLost
		sess.RecoveryAttempted = true
		sess.ModeNote = "recovery failed before ready: " + why
		why = sess.ModeNote
	}
	// The process may have been created successfully but exited before
	// the first task could be delivered (e.g. a missing executable).
	startFailed := sess.Status == SessStarting && status == SessExited && (why == "agent exited" || code != "" && code != "0")
	if startFailed {
		where := "this server"
		if sess.Machine != "" {
			where = sess.Machine
		}
		exit := ""
		if code != "" {
			exit = " (exit " + code + ")"
		}
		why = fmt.Sprintf("%s failed to start on %s%s. Check the harness installation and sign-in", agent.DisplayName(sess.Agent), where, exit)
		sess.StartError = why
	}
	sess.Recovering = false
	if status == SessLost {
		sess.LostPrompt = sess.LostPrompt || sess.Status == SessWaiting || len(sess.Permissions) > 0
	}
	sess.Status, sess.ExitCode, sess.Updated, sess.ActiveAt = status, code, s.now(), s.now()
	sess.setPermissions(nil)
	sess.StopAsked, sess.StopWhy = nil, "" // nothing left to close
	s.emit(Event{Type: "session.status", Session: sess.ID, Status: status, Text: why})
	for _, t := range s.reg.Tasks {
		if t.Session != sess.ID || !t.open() {
			continue
		}
		if t.ProjectJob != nil && t.Status == TaskRunning {
			continue // the verified Docker process owns this job's lifetime
		}
		if t.Channel != "" && t.Status == TaskQueued && !startFailed {
			// Never delivered: back to its channel's queue, for a new session.
			t.Session, t.Continues = "", ""
			s.emit(Event{Type: "task.requeued", Task: t.ID, Status: t.Status})
			continue
		}
		s.finishLocked(t, taskStatus, "", why)
	}
}

func (s *Server) emit(e Event) {
	if e.Channel == "" {
		e.Channel = s.channelOfLocked(e)
	}
	s.reg.Seq++
	e.Seq, e.Time = s.reg.Seq, time.Now()
	s.recordMainDecisionLocked(e)
	s.publishLocked(e)
}

func (s *Server) publishLocked(e Event) {
	s.writeEventLocked(e) // events.jsonl, rotated at its cap (retention.go)
	for ch := range s.subs {
		select {
		case ch <- e:
		default: // slow subscriber: drop rather than block the server
			s.dlog("srv.sse.drop", map[string]any{"type": e.Type, "session": e.Session, "task": e.Task})
		}
	}
	s.diagEventLocked(e)
	s.jobObserveLocked(e) // the voice jobs' steps (pacing.go)
	s.vocabEventLocked(e) // a list to rebuild (vocab.go)
}

func (s *Server) saveLocked() {
	seq := s.reg.Seq
	s.reg.Seq += int64(len(s.watchdogEvents))
	if err := s.reg.save(s.cfg.registryPath()); err != nil {
		s.reg.Seq = seq
		fmt.Fprintln(os.Stderr, "switchboard: saving registry:", err)
		return
	}
	for i, event := range s.watchdogEvents {
		event.Seq, event.Time = seq+int64(i)+1, s.now()
		s.publishLocked(event)
	}
	s.watchdogEvents = nil
	s.watchdogDirty = false
}

// agentList is used by the API.
func (s *Server) agentList() []map[string]any {
	var out []map[string]any
	for _, n := range agent.Names(s.cfg.Agents) {
		d := s.cfg.Agents[n]
		a := map[string]any{"name": n, "command": d.Command, "display": agent.DisplayName(n)}
		if d.Container != nil && !s.hostWorker(d) {
			a["image"] = d.Container.Image
			if d.Container.Role != "" {
				a["role"] = d.Container.Role
			}
		}
		out = append(out, a)
	}
	return out
}
