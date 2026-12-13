// Package diag keeps voice diagnostics: what the iPhone app and the server
// did, event by event, so a small voice bug can be read back from logs
// (docs/diagnostics.md).
//
// Everything lives under <state>/diag/<client>/YYYY-MM-DD.jsonl, one JSON
// object per line: the app's events per paired device (POST /diag), the
// server's own under "server". Files older than the retention are removed.
// No audio, tokens, keys or pairing links are ever written: the app sends
// only metadata, the server logs lengths and a short head of texts, and
// both redact anything named or shaped like a secret (internal/redact).
package diag

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"switchboard/internal/redact"
)

const (
	// MaxBody caps one POST /diag body.
	MaxBody = 1 << 20
	// MaxEvents caps the events in one batch.
	MaxEvents = 5000
	// MaxEvent caps one event's encoded size; bigger ones are dropped.
	MaxEvent = 16 << 10
	// Retain is how long the files are kept by default.
	Retain = 7 * 24 * time.Hour
	// ServerClient is the folder of the server's own events.
	ServerClient = "server"
	// HeadLen is how much of a text the server logs (with its length).
	HeadLen    = 40
	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02T15:04:05.000Z07:00"
)

// ErrTooMany is a batch over MaxEvents.
var ErrTooMany = fmt.Errorf("too many events in one batch (at most %d)", MaxEvents)

// Store writes and prunes the files under Root.
type Store struct {
	Root   string
	Retain time.Duration
	Now    func() time.Time

	mu        sync.Mutex
	lastPrune time.Time
	start     time.Time
}

// NewStore keeps diagnostics under root (<state>/diag).
func NewStore(root string) *Store {
	return &Store{Root: root, Retain: Retain, Now: time.Now, start: time.Now()}
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SafeName makes a device name a folder name: letters, digits, . _ - only,
// never the server's own folder or a hidden one.
func SafeName(name string) string {
	n := strings.Trim(unsafeName.ReplaceAllString(strings.TrimSpace(redact.String(name)), "-"), "-.")
	if n == "" {
		n = "device"
	}
	if len(n) > 64 {
		n = n[:64]
	}
	if n == ServerClient {
		n = "device-" + n
	}
	return n
}

// Append stores a batch from one client (a device name): each event must
// be a JSON object; others, and ones over MaxEvent, are skipped. Each kept
// event gets "recv", the server's time it arrived (the phone's clock may
// be off). Returns how many were kept.
func (s *Store) Append(client string, events []json.RawMessage) (int, error) {
	if len(events) > MaxEvents {
		return 0, ErrTooMany
	}
	now := s.Now()
	recv := now.UTC().Format(timeLayout)
	var buf bytes.Buffer
	kept := 0
	for _, raw := range events {
		if len(raw) > MaxEvent {
			continue
		}
		var obj map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber() // numbers are written back as they came
		if dec.Decode(&obj) != nil || obj == nil {
			continue
		}
		obj = redact.Value(obj).(map[string]any) // the app redacts too; this is the server's own check
		obj["recv"] = recv
		line, err := json.Marshal(obj)
		if err != nil {
			continue
		}
		buf.Write(line)
		buf.WriteByte('\n')
		kept++
	}
	if kept == 0 {
		return 0, nil
	}
	return kept, s.write(SafeName(client), now, buf.Bytes())
}

func (s *Store) write(client string, now time.Time, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.Root, client)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, now.UTC().Format(dayLayout)+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if now.Sub(s.lastPrune) >= time.Hour {
		s.lastPrune = now
		s.pruneLocked(now)
	}
	return err
}

// Prune removes day files older than the retention.
func (s *Store) Prune() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.Now())
}

func (s *Store) pruneLocked(now time.Time) {
	retain := s.Retain
	if retain <= 0 {
		retain = Retain
	}
	cutoff := now.UTC().Add(-retain).Format(dayLayout)
	clients, _ := os.ReadDir(s.Root)
	for _, c := range clients {
		if !c.IsDir() {
			continue
		}
		dir := filepath.Join(s.Root, c.Name())
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			day, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if ok && len(day) == len(dayLayout) && day < cutoff {
				_ = os.Remove(filepath.Join(dir, f.Name()))
			}
		}
	}
}

// Log writes one of the server's own events: ev and fields, with t (the
// time, ms) and mono (seconds since the server started). Fields named
// t, mono or ev are overwritten. Never fails the caller.
func (s *Store) Log(ev string, fields map[string]any) {
	if s == nil {
		return
	}
	now := s.Now()
	obj := make(map[string]any, len(fields)+3)
	for k, v := range fields {
		k = redact.String(k)
		switch {
		case redact.Key(k):
			obj[k] = redact.Mark
		default:
			if s, ok := v.(string); ok {
				obj[k] = redact.String(s)
			} else if e, ok := v.(error); ok {
				obj[k] = redact.String(e.Error())
			} else {
				obj[k] = redact.Value(v)
			}
		}
	}
	obj["t"] = now.UTC().Format(timeLayout)
	obj["mono"] = float64(now.Sub(s.start).Milliseconds()) / 1000
	obj["ev"] = redact.String(ev)
	line, err := json.Marshal(obj)
	if err != nil {
		return
	}
	_ = s.write(ServerClient, now, append(line, '\n'))
}

// Text is what the server logs of a text: its length and first HeadLen
// characters.
func Text(text string) map[string]any {
	r := []rune(text)
	head := r
	if len(head) > HeadLen {
		head = head[:HeadLen]
	}
	return map[string]any{"len": len(r), "head": string(head)}
}

// With returns fields plus a text's length and head under name_len and
// name_head.
func With(fields map[string]any, name, text string) map[string]any {
	t := Text(text)
	fields[name+"_len"] = t["len"]
	fields[name+"_head"] = t["head"]
	return fields
}

// ---- reading ----

// Event is one line read back.
type Event struct {
	T      time.Time
	Client string
	Fields map[string]any
	// order: the file and line it came from, for a stable sort.
	order int
}

// Seq is the event's place in the order its Reader read it: unique per Reader.
func (e Event) Seq() int { return e.order }

// Filter picks what Merge keeps. An empty Client is every client.
type Filter struct {
	Client string
	Since  time.Time // zero: everything kept
	Conv   string
}

// Reader reads the files under Root, remembering how far it got in each,
// so Poll returns only what was added since (`switchboard diag --follow`).
type Reader struct {
	Root    string
	offsets map[string]int64
	seq     int
}

// NewReader reads root (<state>/diag).
func NewReader(root string) *Reader { return &Reader{Root: root, offsets: map[string]int64{}} }

// Poll reads every line added since the last Poll (all of it the first
// time), in no particular order: Merge sorts.
func (r *Reader) Poll(since time.Time) ([]Event, error) {
	clients, err := os.ReadDir(r.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	minDay := ""
	if !since.IsZero() {
		minDay = since.UTC().Format(dayLayout)
	}
	var out []Event
	for _, c := range clients {
		if !c.IsDir() {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(r.Root, c.Name()))
		for _, f := range files {
			day, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if !ok || day < minDay {
				continue
			}
			evs, err := r.readFile(c.Name(), filepath.Join(r.Root, c.Name(), f.Name()))
			if err != nil {
				return nil, err
			}
			out = append(out, evs...)
		}
	}
	return out, nil
}

func (r *Reader) readFile(client, path string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	off := r.offsets[path]
	if off > int64(len(data)) {
		off = 0 // replaced
	}
	rest := data[off:]
	// Only whole lines: one being written is read next time.
	end := bytes.LastIndexByte(rest, '\n')
	if end < 0 {
		return nil, nil
	}
	r.offsets[path] = off + int64(end) + 1
	var out []Event
	for _, line := range bytes.Split(rest[:end], []byte{'\n'}) {
		var fields map[string]any
		if len(bytes.TrimSpace(line)) == 0 || json.Unmarshal(line, &fields) != nil {
			continue
		}
		ts, _ := fields["t"].(string)
		t, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			continue
		}
		r.seq++
		out = append(out, Event{T: t, Client: client, Fields: fields, order: r.seq})
	}
	return out, nil
}

// Merge filters events and sorts them by time (ties keep the order read).
// With a conversation, the server's events count when they are about a
// task that conversation sent, or fall inside its time span.
func Merge(events []Event, f Filter) []Event {
	var tasks = map[string]bool{}
	var first, last time.Time
	if f.Conv != "" {
		for _, e := range events {
			if e.Client == ServerClient || str(e.Fields, "conv") != f.Conv {
				continue
			}
			if t := str(e.Fields, "task"); t != "" {
				tasks[t] = true
			}
			if first.IsZero() || e.T.Before(first) {
				first = e.T
			}
			if e.T.After(last) {
				last = e.T
			}
		}
	}
	var out []Event
	for _, e := range events {
		if !f.Since.IsZero() && e.T.Before(f.Since) {
			continue
		}
		if f.Client != "" && e.Client != ServerClient && e.Client != SafeName(f.Client) && e.Client != f.Client {
			continue
		}
		if f.Client == ServerClient && e.Client != ServerClient {
			continue
		}
		if f.Conv != "" {
			if e.Client != ServerClient {
				if str(e.Fields, "conv") != f.Conv {
					continue
				}
			} else {
				inSpan := !first.IsZero() && !e.T.Before(first.Add(-2*time.Second)) && !e.T.After(last.Add(2*time.Second))
				if !tasks[str(e.Fields, "task")] && !inSpan {
					continue
				}
			}
		}
		out = append(out, e)
	}
	sortEvents(out)
	return out
}

func sortEvents(evs []Event) {
	slices.SortStableFunc(evs, func(a, b Event) int {
		if c := a.T.Compare(b.T); c != 0 {
			return c
		}
		return a.order - b.order
	})
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// skipped in Format's key=value list: shown in the columns, or noise.
var shown = map[string]bool{"t": true, "mono": true, "ev": true, "conv": true, "recv": true}

// Format is one readable line:
//
//	10:42:07.312 iPhone   c3f9 call.phase        to=listening from=sending ms=412
//
// time (local), client, the conversation's first 4 characters (or -),
// the event, then the other fields as key=value, sorted by key.
func Format(e Event, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	conv := str(e.Fields, "conv")
	if len(conv) > 4 {
		conv = conv[:4]
	}
	if conv == "" {
		conv = "-"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %-10s %-4s %-22s", e.T.In(loc).Format("15:04:05.000"), clip(e.Client, 10), conv, str(e.Fields, "ev"))
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		if !shown[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		b.WriteByte(' ')
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(value(e.Fields[k]))
	}
	return strings.TrimRight(b.String(), " ")
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func value(v any) string {
	switch x := v.(type) {
	case string:
		if x == "" || strings.ContainsAny(x, " \t\n\"=") {
			q, _ := json.Marshal(x)
			return string(q)
		}
		return x
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(x, 'f', 3, 64), "0"), ".")
	case nil:
		return "null"
	default:
		j, _ := json.Marshal(x)
		return string(j)
	}
}
