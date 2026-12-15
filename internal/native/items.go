// Package native holds a structured session's transcript: the normalized
// items of docs/native-sessions.md §3.3, the stream ops that make and change
// them (§3.4), the journal that keeps them across server restarts, and the
// adapters that fold a harness's own events into them (opencode.go).
//
// Items are kept as JSON objects, so an op can patch any field and the app
// reads the same shape the server stores. Every op gets a per-session
// sequence number; a client that knows seq N asks for what came after it.
package native

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
)

// Item is one thing on the session page: a message, a tool call, a helper.
// It always has "id" and "type".
type Item map[string]any

// ID is the item's id.
func (it Item) ID() string { s, _ := it["id"].(string); return s }

// Type is the item's type (user_message, assistant_text, tool_call, ...).
func (it Item) Type() string { s, _ := it["type"].(string); return s }

// Str reads a string field ("" when missing).
func (it Item) Str(k string) string { s, _ := it[k].(string); return s }

// Int reads a number field (0 when missing).
func (it Item) Int(k string) int {
	switch v := it[k].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

func (it Item) clone() Item {
	c := make(Item, len(it))
	for k, v := range it {
		c[k] = v
	}
	return c
}

// State is the session-level state the page header and the floating card
// read: busy shows the stop button, running is "N running ⌄", activity is
// the one-line "Running wc -l notes.txt".
type State struct {
	Status   string `json:"status,omitempty"`
	Busy     bool   `json:"busy"`
	Running  int    `json:"running"`
	Host     string `json:"host,omitempty"`
	Online   bool   `json:"online"`
	Activity string `json:"activity,omitempty"`
	// Harness and HarnessSession name the harness and its own session id.
	Harness        string `json:"harness,omitempty"`
	HarnessSession string `json:"harness_session,omitempty"`
	// Since is when the current turn started (RFC 3339), while busy.
	Since string `json:"since,omitempty"`
}

// Op is one change, as stored in items.jsonl and sent on the stream:
// add (a new item, whole), delta (text appended to a field), update (some
// fields patched), done (the finished item, whole), state (the session).
type Op struct {
	Seq     int64          `json:"seq"`
	Op      string         `json:"op"`
	Item    Item           `json:"item,omitempty"`
	ID      string         `json:"id,omitempty"`
	Field   string         `json:"field,omitempty"`
	Append  string         `json:"append,omitempty"`
	Patch   map[string]any `json:"patch,omitempty"`
	Session *State         `json:"session,omitempty"`
	// Raw is how far the harness's raw stream had been read when this op
	// was stored (journal only: where to go on after a restart).
	Raw int64 `json:"raw,omitempty"`
}

// Transcript is the folded items, in the order they were made.
type Transcript struct {
	Order []string
	Items map[string]Item
	Seq   int64
	State State
	// RawOff is how far the raw stream has been folded.
	RawOff int64
}

// NewTranscript is an empty transcript.
func NewTranscript() *Transcript { return &Transcript{Items: map[string]Item{}} }

// Get returns an item by id (nil when there is none).
func (t *Transcript) Get(id string) Item { return t.Items[id] }

// Apply folds one op in.
func (t *Transcript) Apply(op Op) {
	if op.Seq > t.Seq {
		t.Seq = op.Seq
	}
	if op.Raw > t.RawOff {
		t.RawOff = op.Raw
	}
	switch op.Op {
	case "add", "done":
		id := op.Item.ID()
		if id == "" {
			return
		}
		if _, ok := t.Items[id]; !ok {
			t.Order = append(t.Order, id)
		}
		t.Items[id] = op.Item.clone()
	case "delta":
		if it := t.Items[op.ID]; it != nil {
			s, _ := it[op.Field].(string)
			it[op.Field] = s + op.Append
		}
	case "update":
		if it := t.Items[op.ID]; it != nil {
			for k, v := range op.Patch {
				if v == nil {
					delete(it, k)
				} else {
					it[k] = v
				}
			}
		}
	case "state":
		if op.Session != nil {
			t.State = *op.Session
		}
	}
}

// List returns the items in order (copies).
func (t *Transcript) List() []Item {
	out := make([]Item, 0, len(t.Order))
	for _, id := range t.Order {
		out = append(out, t.Items[id].clone())
	}
	return out
}

// Snapshot is GET /sessions/{id}/items: the folded items and the state.
type Snapshot struct {
	Seq   int64  `json:"seq"`
	Items []Item `json:"items"`
	State State  `json:"state"`
}

// ---- the journal ----

// Journal is one session's items.jsonl: every op, appended, folded into a
// Transcript in memory, and pushed to whoever streams the session.
type Journal struct {
	path   string
	mu     sync.Mutex
	t      *Transcript
	ops    []Op // append-only; published entries are immutable
	suffix int  // index of the first op after the most recent gap
	subs   map[chan Op]int64
	// pending: ops made but not yet written (Flush writes them).
	pending []Op
}

// OpenJournal loads a journal (an empty one when the file is missing). A
// torn last line (the server died mid-write) is cut off.
func OpenJournal(path string) (*Journal, error) {
	j := &Journal{path: path, t: NewTranscript(), subs: map[chan Op]int64{}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	var good int64
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			var op Op
			if json.Unmarshal(bytes.TrimSpace(line), &op) == nil && op.Seq > j.t.Seq {
				j.t.Apply(op)
				j.remember(op)
			}
			good += int64(len(line))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if st, err := os.Stat(path); err == nil && st.Size() > good {
		_ = os.Truncate(path, good)
	}
	return j, nil
}

func (j *Journal) remember(op Op) {
	if n := len(j.ops); n > 0 && j.ops[n-1].Seq != op.Seq-1 {
		j.suffix = n
	}
	j.ops = append(j.ops, op)
}

// Lock gives the folder the transcript; Unlock lets go of it. Ops made
// with Add in between are applied at once and written by Flush.
func (j *Journal) Lock() *Transcript { j.mu.Lock(); return j.t }

// Unlock releases the journal.
func (j *Journal) Unlock() { j.mu.Unlock() }

// Add makes one op (call between Lock and Unlock): it gets the next seq
// and is applied now. A delta right after another to the same field joins
// it, so a burst of tokens is stored and sent as one op.
func (j *Journal) Add(op Op) {
	if op.Op == "delta" && len(j.pending) > 0 {
		last := &j.pending[len(j.pending)-1]
		if last.Op == "delta" && last.ID == op.ID && last.Field == op.Field {
			last.Append += op.Append
			j.t.Apply(Op{Op: "delta", ID: op.ID, Field: op.Field, Append: op.Append})
			return
		}
	}
	op.Seq = j.t.Seq + 1
	op.Raw = 0
	j.t.Apply(op)
	j.pending = append(j.pending, op)
}

// Flush writes the pending ops (call between Lock and Unlock), marking the
// last with raw, how far the harness's stream was read; then streams them.
func (j *Journal) Flush(raw int64) error {
	if len(j.pending) == 0 && raw <= j.t.RawOff {
		return nil
	}
	if len(j.pending) == 0 {
		// Nothing to show, but the read position moved: a state op keeps it.
		s := j.t.State
		j.pending = append(j.pending, Op{Seq: j.t.Seq + 1, Op: "state", Session: &s})
		j.t.Seq++
	}
	j.pending[len(j.pending)-1].Raw = raw
	if raw > j.t.RawOff {
		j.t.RawOff = raw
	}
	var buf bytes.Buffer
	for _, op := range j.pending {
		data, err := json.Marshal(op)
		if err != nil {
			continue
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	f, err := os.OpenFile(j.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(buf.Bytes()) // one write: a crash leaves at most a torn last line
	cerr := f.Close()
	for _, op := range j.pending {
		op.Raw = 0
		j.remember(op)
		if len(j.subs) == 0 {
			continue
		}
		pub := publicOp(op)
		for ch, after := range j.subs {
			if op.Seq <= after {
				continue
			}
			select {
			case ch <- pub:
			default:
				// A reader this far behind is cut off: it reconnects with
				// the last seq it has and catches up from there.
				delete(j.subs, ch)
				close(ch)
			}
		}
	}
	j.pending = nil
	if werr != nil {
		return werr
	}
	return cerr
}

// Snapshot returns the folded items. tail > 0 keeps only the last tail
// top-level items (and their state), for the floating card.
func (j *Journal) Snapshot(tail int) Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	items := j.t.List()
	if tail > 0 {
		var top []Item
		for _, it := range items {
			if it["parent"] == nil {
				top = append(top, it)
			}
		}
		if len(top) > tail {
			top = top[len(top)-tail:]
		}
		items = top
	}
	if items == nil {
		items = []Item{}
	}
	for _, it := range items {
		stripPrivate(it)
	}
	return Snapshot{Seq: j.t.Seq, Items: items, State: j.t.State}
}

// State returns the session state.
func (j *Journal) State() State {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.t.State
}

// Replay is an immutable range of journal ops captured at subscription time.
type Replay struct {
	Seq   int64 // current snapshot sequence at subscription time
	Total int   // number of ops stored in the journal
	ops   []Op
}

// Len returns the number of ops to replay.
func (r Replay) Len() int { return len(r.ops) }

// At returns the public op at replay index i.
func (r Replay) At(i int) Op { return publicOp(r.ops[i]) }

// Subscribe captures the ops after seq and registers for subsequent ops in
// one lock acquisition. A replay can be read without holding the lock. If a
// required op is missing or seq is ahead, the client must re-read /items.
func (j *Journal) Subscribe(seq int64) (past Replay, live <-chan Op, cancel func(), ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	seq = max(0, seq)
	if seq > j.t.Seq {
		return Replay{}, nil, func() {}, false
	}
	n := len(j.ops)
	past = Replay{Seq: j.t.Seq, Total: n}
	if n > 0 && seq < j.ops[n-1].Seq {
		first := j.ops[j.suffix].Seq
		if seq < first-1 {
			return Replay{}, nil, func() {}, false
		}
		start := j.suffix + int(seq+1-first)
		past.ops = j.ops[start:n:n]
	}
	ch := make(chan Op, 256)
	j.subs[ch] = seq
	return past, ch, func() {
		j.mu.Lock()
		delete(j.subs, ch)
		j.mu.Unlock()
	}, true
}

// Since returns a copy of the replay ops and the subsequent live subscription.
func (j *Journal) Since(seq int64) (past []Op, live <-chan Op, cancel func(), ok bool) {
	r, live, cancel, ok := j.Subscribe(seq)
	if r.Len() > 0 {
		past = make([]Op, r.Len())
		for i := range past {
			past[i] = r.At(i)
		}
	}
	return past, live, cancel, ok
}

// Private fields (a leading "_") are the adapter's notes on an item; the
// app never sees them.
func stripPrivate(it Item) {
	for k := range it {
		if len(k) > 0 && k[0] == '_' {
			delete(it, k)
		}
	}
}

// publicOp is op as streamed: without the adapter's private fields or
// the journal's raw offset.
func publicOp(op Op) Op {
	op.Raw = 0
	if op.Op == "delta" && len(op.Field) > 0 && op.Field[0] == '_' {
		return Op{Seq: op.Seq, Op: "noop"}
	}
	if op.Item != nil {
		op.Item = op.Item.clone()
		stripPrivate(op.Item)
	}
	if op.Patch != nil {
		p := make(map[string]any, len(op.Patch))
		for k, v := range op.Patch {
			if len(k) == 0 || k[0] != '_' {
				p[k] = v
			}
		}
		if len(p) == 0 && op.Op == "update" {
			return Op{Seq: op.Seq, Op: "noop"}
		}
		op.Patch = p
	}
	return op
}

// Public is op as streamed to the app.
func Public(op Op) Op { return publicOp(op) }
