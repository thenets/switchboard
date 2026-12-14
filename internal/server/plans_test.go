package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"switchboard/internal/fsutil"
)

// A registry as schema 1 wrote it: two schedules (a paused timer that
// failed twice, an event trigger), a message one of them queued, and a
// field from a newer binary.
const schema1WithSchedules = `{
  "schema": 1,
  "sessions": [{"id": "s1", "agent": "fake", "status": "exited", "updated": "2026-01-02T03:04:05Z", "active_at": "2026-01-02T03:04:05Z", "channel": "c1"}],
  "tasks": [{"id": "t1", "session": "s1", "text": "check the backups", "status": "done", "reply": "all fine",
             "created": "2026-01-02T03:00:00Z", "channel": "c1", "origin": "schedule", "fresh": true, "schedule": "sc1", "limit_min": 30}],
  "seq": 42,
  "settings": {"main_starts_workers": "ask", "session_policy": "auto"},
  "channels": [{"id": "c1", "name": "ops", "repo": "/r", "dir": "/r", "agent": "fake", "created": "2026-01-01T00:00:00Z"},
               {"id": "c2", "name": "deploy", "repo": "/d", "dir": "/d", "agent": "fake", "created": "2026-01-01T00:00:00Z"}],
  "schedules": [
    {"id": "sc1", "channel": "c1", "text": "check the backups", "every": "30m0s", "next_run": "2026-01-02T03:30:00Z",
     "last_run": "2026-01-02T03:00:00Z", "last_task": "t1", "failures": 2, "paused": true, "paused_why": "paused by Luiz",
     "max_retries": 1, "limit_min": 45, "created_by": "main", "created": "2026-01-01T10:00:00Z"},
    {"id": "sc2", "channel": "c2", "text": "ship it", "on": "done:c1", "failures": 0, "max_retries": 2, "limit_min": 30,
     "created_by": "luiz", "created": "2026-01-01T11:00:00Z"}
  ],
  "requests": [{"id": "r1", "kind": "schedule.delete", "target": "sc2", "label": "the schedule on #deploy", "title": "Remove a schedule on #deploy?", "asked": "2026-01-02T00:00:00Z"}],
  "from_the_future": {"kept": true}
}`

func TestMigrationFoldsSchedulesIntoPlans(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	os.WriteFile(path, []byte(schema1WithSchedules), 0o600)

	r, err := loadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.Schema != 2 || len(r.Schedules) != 0 || len(r.Plans) != 2 {
		t.Fatalf("schema %d, %d schedules, %d plans", r.Schema, len(r.Schedules), len(r.Plans))
	}
	p := r.Plans[0]
	next, _ := time.Parse(time.RFC3339, "2026-01-02T03:30:00Z")
	if p.ID != "sc1" || p.Channel != "c1" || p.Title != "check the backups" ||
		p.Trigger.Kind != TrigEvery || p.Trigger.Every != "30m0s" || !p.Trigger.NextRun.Equal(next) ||
		!p.Paused || p.PausedWhy != "paused by Luiz" || p.Failures != 2 || p.MaxRetries != 1 || p.LimitMin != 45 ||
		p.LastTask != "t1" || p.LastRun == nil || p.CreatedBy != "main" {
		t.Fatalf("timer schedule became %+v", p)
	}
	if len(p.Steps) != 1 || p.Steps[0].Text != "check the backups" || p.Steps[0].Author != "main" || p.Steps[0].ID != "s1" {
		t.Fatalf("its step: %+v", p.Steps)
	}
	if len(p.Revs) != 2 || p.Revs[0].Op != RevCreate || p.Revs[1].Op != RevAdd || p.Steps[0].Rev != 2 {
		t.Fatalf("its history: %+v", p.Revs)
	}
	if e := r.Plans[1]; e.ID != "sc2" || e.Trigger.Kind != TrigEvent || e.Trigger.Event != "done:c1" || e.Trigger.NextRun != nil {
		t.Fatalf("event schedule became %+v", e)
	}
	// The same thing through /schedules' eyes.
	if got := p.schedule(); got.Every != "30m0s" || got.Text != "check the backups" || got.On != "" || !got.Paused || got.MaxRetries != 1 {
		t.Fatalf("as a schedule: %+v", got)
	}

	// The file as it was is kept; the new one has no schedules, the rest
	// unchanged, the newer binary's field kept.
	if snap, _ := os.ReadFile(path + ".schema-1"); string(snap) != schema1WithSchedules {
		t.Fatal("no snapshot of schema 1")
	}
	var before, after map[string]json.RawMessage
	json.Unmarshal([]byte(schema1WithSchedules), &before)
	json.Unmarshal(readFile(t, path), &after)
	if _, ok := after["schedules"]; ok {
		t.Fatal("schedules still in the file")
	}
	if n, _ := fsutil.SchemaOf(readFile(t, path)); n != 2 {
		t.Fatalf("written schema %d", n)
	}
	for _, k := range []string{"sessions", "tasks", "seq", "settings", "channels", "requests", "from_the_future"} {
		if !sameJSON(t, before[k], after[k]) {
			t.Errorf("%s changed:\n%s\n%s", k, before[k], after[k])
		}
	}

	// Loaded again: nothing runs twice.
	os.Remove(path + ".schema-1")
	r2, err := loadRegistry(path)
	if err != nil || len(r2.Plans) != 2 || len(r2.Plans[0].Revs) != 2 {
		t.Fatalf("second load: %v %+v", err, r2)
	}
	if _, err := os.Stat(path + ".schema-1"); !os.IsNotExist(err) {
		t.Fatal("migrated again")
	}
}

// sameJSON compares two JSON values, ignoring layout and the zero fields
// the Go types leave out.
func sameJSON(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	norm := func(m json.RawMessage) any {
		var v any
		if len(m) > 0 {
			json.Unmarshal(m, &v)
		}
		return dropZero(v)
	}
	return reflect.DeepEqual(norm(a), norm(b))
}

func dropZero(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			e = dropZero(e)
			switch z := e.(type) {
			case bool:
				if !z {
					continue
				}
			case string:
				if z == "" || z == "0001-01-01T00:00:00Z" {
					continue
				}
			case float64:
				if z == 0 {
					continue
				}
			case nil:
				continue
			}
			out[k] = e
		}
		return out
	case []any:
		for i := range x {
			x[i] = dropZero(x[i])
		}
	}
	return v
}

// A torn registry.json falls back to its .prev, which is migrated too.
func TestMigrationFromTheLastGoodCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	os.WriteFile(path, []byte(`{"schema": 1, "sessions": [`), 0o600)
	os.WriteFile(path+fsutil.PrevSuffix, []byte(schema1WithSchedules), 0o600)
	r, err := loadRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.Schema != 2 || len(r.Plans) != 2 || r.Plans[1].Steps[0].Text != "ship it" {
		t.Fatalf("from .prev: %+v", r.Plans)
	}
}

// A migrated schedule keeps its Main provenance, including when its
// first post-upgrade timer fires.
func TestMigratedSchedulesRun(t *testing.T) {
	h := newFakeHost()
	dir := t.TempDir()
	reg := strings.Replace(schema1WithSchedules, `"paused": true`, `"paused": false`, 1)
	reg = strings.Replace(reg, `"/r"`, `"`+t.TempDir()+`"`, 2)
	reg = strings.Replace(reg, `"/d"`, `"`+t.TempDir()+`"`, 2)
	os.WriteFile(filepath.Join(dir, "registry.json"), []byte(reg), 0o600)
	s := newTestServer(t, dir, h)
	s.cfg.ChannelsDir = t.TempDir()
	tick(s) // next_run is long past: one run, no catch-up
	ts, _ := s.ChannelTasks("ops")
	var run *Task
	for i := range ts {
		if ts[i].ID != "t1" {
			run = &ts[i]
		}
	}
	if run == nil || run.Text != "check the backups" || run.Schedule != "sc1" || run.Plan != "sc1" || run.LimitMin != 45 || run.Origin != OriginMain || run.Status != TaskFailed || len(h.started) != 0 {
		t.Fatalf("no run of the migrated schedule: %+v", ts)
	}
	scheds := s.Schedules(luiz)
	if len(scheds) != 2 || scheds[0].ID != "sc1" || scheds[0].LastTask == "" || scheds[1].On != "done:c1" {
		t.Fatalf("schedules %+v", scheds)
	}
}

func TestSchedulesAPIStaysTheSame(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	a := newAPICaller(t, s)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	code, b := a.do(a.owner, "POST", "/schedules", map[string]any{"channel": "ops", "text": "check the backups", "every": "1h"})
	if code != 200 {
		t.Fatalf("add: %d %s", code, b)
	}
	var sch map[string]any
	json.Unmarshal([]byte(b), &sch)
	id, _ := sch["id"].(string)
	for _, k := range []string{"id", "channel", "text", "every", "next_run", "failures", "max_retries", "limit_min", "created"} {
		if _, ok := sch[k]; !ok {
			t.Errorf("no %q in %s", k, b)
		}
	}
	if !strings.HasPrefix(id, "sc") || sch["text"] != "check the backups" || sch["every"] != "1h0m0s" {
		t.Fatalf("schedule %s", b)
	}
	if _, b := a.do(a.owner, "GET", "/schedules", nil); !strings.Contains(b, `"id":"`+id+`"`) {
		t.Fatalf("list %s", b)
	}
	if code, b := a.do(a.owner, "POST", "/schedules/"+id+"/pause", nil); code != 200 || !strings.Contains(b, `"paused":true`) {
		t.Fatalf("pause %d %s", code, b)
	}
	if code, b := a.do(a.owner, "POST", "/schedules/"+id+"/resume", nil); code != 200 || strings.Contains(b, `"paused":true`) {
		t.Fatalf("resume %d %s", code, b)
	}
	// It is a task with one step, too.
	if code, b := a.do(a.owner, "GET", "/plans/"+id, nil); code != 200 || !strings.Contains(b, `"text":"check the backups"`) || !strings.Contains(b, `"kind":"every"`) {
		t.Fatalf("as a task: %d %s", code, b)
	}
	if code, _ := a.do(a.owner, "DELETE", "/schedules/"+id, nil); code != 200 {
		t.Fatal("delete")
	}
	if _, b := a.do(a.owner, "GET", "/schedules", nil); b != "[]\n" {
		t.Fatalf("after delete %q", b)
	}
}

func newPlan(t *testing.T, s *Server, steps ...string) Plan {
	t.Helper()
	var sp []StepSpec
	for _, x := range steps {
		sp = append(sp, StepSpec{Text: x})
	}
	p, err := s.CreatePlan(PlanSpec{Channel: "ops", Title: "Nightly", Steps: sp}, luiz)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanEditsAreRevisionsWithAuthorsAndUndo(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	p := newPlan(t, s, "back up the database", "check the backup")
	if p.Trigger.Kind != TrigNow || len(p.Steps) != 2 || len(p.Revs) != 3 || p.Steps[1].ID != "s2" {
		t.Fatalf("new plan %+v", p)
	}

	// Luiz changes a step; the channel adds one, and must say why.
	text := "back up the database and the files"
	if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s1", Text: &text}, luiz); err != nil {
		t.Fatal(err)
	}
	add := "email Luiz the size"
	s.mu.Lock()
	_, err := s.editPlanLocked(p.ID, PlanEdit{Op: RevAdd, Text: &add}, AuthorChannel)
	s.mu.Unlock()
	if err == nil {
		t.Fatal("the channel changed the plan without a reason")
	}
	s.mu.Lock()
	res, err := s.editPlanLocked(p.ID, PlanEdit{Op: RevAdd, Text: &add, After: "s1", Why: "he asked for sizes last week"}, AuthorChannel)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetPlan(p.ID)
	if len(got.Steps) != 3 || got.Steps[1].ID != res.Step || got.Steps[1].Author != AuthorChannel || got.Steps[1].Why != "he asked for sizes last week" {
		t.Fatalf("channel's step: %+v", got.Steps)
	}
	if got.Steps[0].Text != text || got.Steps[0].Author != AuthorLuiz || got.Steps[0].Rev != 4 {
		t.Fatalf("Luiz's edit: %+v", got.Steps[0])
	}

	// Luiz undoes the channel's step; then undoes his own edit.
	if _, err := s.UndoPlan(p.ID, res.Rev, luiz); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UndoPlan(p.ID, 4, luiz); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetPlan(p.ID)
	if len(got.Steps) != 2 || got.Steps[0].Text != "back up the database" {
		t.Fatalf("after undo: %+v", got.Steps)
	}
	last := got.Revs[len(got.Revs)-1]
	if len(got.Revs) != 7 || last.Op != RevUndo || last.Undoes != 4 || last.Author != AuthorLuiz {
		t.Fatalf("history: %d %+v", len(got.Revs), last)
	}
	// An undo can be undone.
	if _, err := s.UndoPlan(p.ID, 7, luiz); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetPlan(p.ID); got.Steps[0].Text != text {
		t.Fatalf("undo of the undo: %+v", got.Steps[0])
	}

	// Dependencies: on a real step, never a loop.
	deps := []string{"s2"}
	if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s1", DependsOn: &deps}, luiz); err != nil {
		t.Fatal(err)
	}
	back := []string{"s1"}
	if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevEdit, Step: "s2", DependsOn: &back}, luiz); err == nil {
		t.Fatal("a dependency loop")
	}
	if _, err := s.EditPlan(p.ID, PlanEdit{Op: RevRemove, Step: "s2"}, luiz); err == nil {
		t.Fatal("removed a step another depends on")
	}
}

func TestPlanTriggers(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	s.CreateChannel("build", t.TempDir(), "", "fake", luiz)
	p := newPlan(t, s, "tidy")
	set := func(tr Trigger) error {
		_, err := s.EditPlan(p.ID, PlanEdit{Op: RevTrigger, Trigger: &tr}, luiz)
		return err
	}
	if set(Trigger{Kind: TrigEvery, Every: "1m"}) == nil {
		t.Error("every 1m")
	}
	if set(Trigger{Kind: TrigEvent, Event: "done:ops"}) == nil {
		t.Error("an event on its own channel")
	}
	if err := set(Trigger{Kind: TrigEvent, Event: "failed:build"}); err != nil {
		t.Error(err)
	}
	at := time.Now().Add(-time.Second)
	if err := set(Trigger{Kind: TrigOn, At: &at}); err != nil {
		t.Fatal(err)
	}
	tick(s)
	tick(s)
	got, _ := s.GetPlan(p.ID)
	if len(got.Runs) != 1 || got.Trigger.NextRun != nil {
		t.Fatalf("an on trigger runs once: %d runs, next %v", len(got.Runs), got.Trigger.NextRun)
	}
	if ts, _ := s.ChannelTasks("ops"); len(ts) != 1 || ts[0].Plan != p.ID || ts[0].Run != got.Runs[0].ID {
		t.Fatalf("its message %+v", ts)
	}
}

func TestPlansAPI(t *testing.T) {
	h := newFakeHost()
	s := newChannelServer(t, h)
	a := newAPICaller(t, s)
	s.CreateChannel("ops", t.TempDir(), "", "fake", luiz)
	code, b := a.do(a.owner, "POST", "/plans", map[string]any{"channel": "ops", "title": "Nightly",
		"steps": []map[string]any{{"text": "back up"}, {"text": "deploy", "needs_approval": true, "depends_on": []string{"s1"}}}})
	if code != 200 {
		t.Fatalf("create %d %s", code, b)
	}
	var p Plan
	json.Unmarshal([]byte(b), &p)
	if !p.Steps[1].NeedsApproval || p.Steps[1].DependsOn[0] != "s1" {
		t.Fatalf("plan %s", b)
	}
	if code, b := a.do(a.owner, "POST", "/plans/"+p.ID+"/edit", map[string]any{"op": "edit", "step": "s1", "text": "back up everything"}); code != 200 || !strings.Contains(b, "back up everything") {
		t.Fatalf("edit %d %s", code, b)
	}
	if code, b := a.do(a.owner, "POST", "/plans/"+p.ID+"/undo", map[string]any{"rev": 4}); code != 200 || !strings.Contains(b, `"steps":[{"id":"s1","text":"back up",`) {
		t.Fatalf("undo %d %s", code, b)
	}
	if _, b := a.do(a.owner, "GET", "/plans?channel=ops", nil); !strings.Contains(b, p.ID) {
		t.Fatalf("list %s", b)
	}
	// A channel's tasks are Luiz's: the main session and workers get 403.
	for _, tok := range []string{a.main, a.agent} {
		if code, _ := a.do(tok, "GET", "/plans", nil); code != 403 {
			t.Errorf("GET /plans by a non-owner: %d", code)
		}
		if code, _ := a.do(tok, "POST", "/plans/"+p.ID+"/edit", map[string]any{"op": "title", "title": "x"}); code != 403 {
			t.Errorf("edit by a non-owner: %d", code)
		}
	}
	if code, _ := a.do(a.owner, "DELETE", "/plans/"+p.ID, nil); code != 200 {
		t.Fatal("delete")
	}
	if code, _ := a.do(a.owner, "GET", "/plans/"+p.ID, nil); code != 404 && code != 400 {
		t.Fatalf("deleted plan still there: %d", code)
	}
}
