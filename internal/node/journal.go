package node

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A session's journal (§5.2) is an append-only log of records with
// sequence numbers, in segment files named by their first seq. The server
// acknowledges what it stored; whole segments below that are trimmed, but
// the last KeepBytes of them stay for screen history. A per-machine cap
// (the daemon's) drops the oldest unconfirmed terminal output first, never
// replies or status records.

// Journal defaults.
const (
	SegmentBytes = 256 << 10
	KeepBytes    = 2 << 20
)

type segment struct {
	first, last uint64
	path        string
	size        int64
}

// Journal is one session's journal.
type Journal struct {
	mu      sync.Mutex
	dir     string
	segs    []*segment
	next    uint64 // seq of the next record
	acked   uint64
	segMax  int64
	keep    int64
	cur     *os.File
	curSize int64
}

// OpenJournal opens (or creates) the journal in dir.
func OpenJournal(dir string) (*Journal, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	j := &Journal{dir: dir, next: 1, segMax: SegmentBytes, keep: KeepBytes}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		first, err := strconv.ParseUint(strings.TrimSuffix(name, ".jsonl"), 10, 64)
		if err != nil {
			continue
		}
		sg := &segment{first: first, path: filepath.Join(dir, name)}
		if fi, err := e.Info(); err == nil {
			sg.size = fi.Size()
		}
		j.segs = append(j.segs, sg)
	}
	sort.Slice(j.segs, func(a, b int) bool { return j.segs[a].first < j.segs[b].first })
	for _, sg := range j.segs {
		sg.last = sg.first - 1
		_ = scanSegment(sg.path, func(r Record) error {
			if r.Seq > sg.last {
				sg.last = r.Seq
			}
			return nil
		})
		if sg.last+1 > j.next {
			j.next = sg.last + 1
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "acked")); err == nil {
		j.acked, _ = strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	}
	if j.acked >= j.next { // a trimmed-empty journal keeps counting after the ack
		j.next = j.acked + 1
	}
	return j, nil
}

// SetLimits changes the segment size and the history kept (tests).
func (j *Journal) SetLimits(segment, keep int64) {
	j.mu.Lock()
	j.segMax, j.keep = segment, keep
	j.mu.Unlock()
}

func scanSegment(path string, fn func(Record) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), MaxFrame)
	for sc.Scan() {
		var r Record
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue // a torn last line after a crash
		}
		if err := fn(r); err != nil {
			return err
		}
	}
	return sc.Err()
}

// Append gives r the next seq and writes it.
func (j *Journal) Append(r Record) (Record, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r.Seq = j.next
	if r.Time.IsZero() {
		r.Time = time.Now()
	}
	line, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	line = append(line, '\n')
	var last *segment
	if n := len(j.segs); n > 0 {
		last = j.segs[n-1]
	}
	if last == nil || last.size+int64(len(line)) > j.segMax && last.size > 0 {
		if j.cur != nil {
			_ = j.cur.Close()
			j.cur = nil
		}
		last = &segment{first: r.Seq, last: r.Seq - 1, path: filepath.Join(j.dir, fmt.Sprintf("%020d.jsonl", r.Seq))}
		j.segs = append(j.segs, last)
	}
	if j.cur == nil || j.cur.Name() != last.path {
		if j.cur != nil {
			_ = j.cur.Close()
		}
		if j.cur, err = os.OpenFile(last.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err != nil {
			return r, err
		}
	}
	if _, err := j.cur.Write(line); err != nil {
		return r, err
	}
	last.size += int64(len(line))
	last.last = r.Seq
	j.next++
	return r, nil
}

// LastSeq is the seq of the newest record (0: none yet).
func (j *Journal) LastSeq() uint64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.next - 1
}

// Acked is the newest seq the server confirmed.
func (j *Journal) Acked() uint64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.acked
}

// ReadAfter calls fn for every record with a seq above after, in order, up
// to max records (0: all).
func (j *Journal) ReadAfter(after uint64, max int, fn func(Record) error) error {
	j.mu.Lock()
	var paths []string
	for _, sg := range j.segs {
		if sg.last > after {
			paths = append(paths, sg.path)
		}
	}
	j.mu.Unlock()
	n := 0
	stop := fmt.Errorf("enough")
	for _, p := range paths {
		err := scanSegment(p, func(r Record) error {
			if r.Seq <= after {
				return nil
			}
			if max > 0 && n >= max {
				return stop
			}
			n++
			return fn(r)
		})
		if err == stop {
			return nil
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Ack records that the server stored everything up to seq, and trims.
func (j *Journal) Ack(seq uint64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if seq <= j.acked {
		return nil
	}
	if seq >= j.next {
		seq = j.next - 1
	}
	j.acked = seq
	if err := os.WriteFile(filepath.Join(j.dir, "acked"), []byte(strconv.FormatUint(seq, 10)), 0o600); err != nil {
		return err
	}
	j.trimLocked(j.keep)
	return nil
}

// trimLocked removes whole segments that are fully acknowledged, keeping
// at least keep bytes of them (the newest) and never the open one.
func (j *Journal) trimLocked(keep int64) int64 {
	var kept, freed int64
	var out []*segment
	for i := len(j.segs) - 1; i >= 0; i-- {
		sg := j.segs[i]
		open := i == len(j.segs)-1
		if open || sg.last > j.acked || kept < keep {
			if sg.last <= j.acked {
				kept += sg.size
			}
			out = append(out, sg)
			continue
		}
		if err := os.Remove(sg.path); err == nil || os.IsNotExist(err) {
			freed += sg.size
			continue
		}
		out = append(out, sg)
	}
	for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
		out[a], out[b] = out[b], out[a]
	}
	j.segs = out
	return freed
}

// TrimHistory drops acknowledged history beyond what the open segment
// holds: the first thing to go under the cap. It returns the bytes freed.
func (j *Journal) TrimHistory() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.trimLocked(0)
}

// Size is the journal's bytes on disk.
func (j *Journal) Size() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	var n int64
	for _, sg := range j.segs {
		n += sg.size
	}
	return n
}

// OldestUnacked is the time of the oldest unconfirmed terminal output
// segment, for the cap's choice of what goes first (zero: none).
func (j *Journal) OldestUnacked() (time.Time, bool) {
	j.mu.Lock()
	var paths []string
	for _, sg := range j.segs {
		if sg.last > j.acked {
			paths = append(paths, sg.path)
		}
	}
	acked := j.acked
	j.mu.Unlock()
	var t time.Time
	found := false
	for _, path := range paths {
		_ = scanSegment(path, func(r Record) error {
			if r.Seq > acked && r.Kind == KindOut {
				t, found = r.Time, true
				return errFound
			}
			return nil
		})
		if found {
			break
		}
	}
	return t, found
}

var errFound = fmt.Errorf("found")

// DropOldestOutput removes the unconfirmed terminal output from the
// oldest segment that has any (replies and status records stay). It
// returns the bytes freed and the output bytes lost.
func (j *Journal) DropOldestOutput() (freed, lost int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for i, sg := range j.segs {
		if sg.last <= j.acked {
			continue
		}
		var keep [][]byte
		dropped := false
		_ = scanSegment(sg.path, func(r Record) error {
			if r.Seq > j.acked && r.Kind == KindOut {
				lost += int64(len(r.Data))
				dropped = true
				return nil
			}
			line, _ := json.Marshal(r)
			keep = append(keep, append(line, '\n'))
			return nil
		})
		if !dropped {
			continue
		}
		var size int64
		tmp := sg.path + ".tmp"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, 0
		}
		for _, l := range keep {
			n, _ := f.Write(l)
			size += int64(n)
		}
		_ = f.Close()
		if i == len(j.segs)-1 && j.cur != nil {
			_ = j.cur.Close()
			j.cur = nil
		}
		if err := os.Rename(tmp, sg.path); err != nil {
			return 0, 0
		}
		freed = sg.size - size
		sg.size = size
		return freed, lost
	}
	return 0, 0
}

// Close closes the open segment.
func (j *Journal) Close() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cur != nil {
		_ = j.cur.Close()
		j.cur = nil
	}
}
