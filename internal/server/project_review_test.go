package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"switchboard/internal/auth"
)

func reviewAPI[T any](t *testing.T, a *apiCaller, token, method, path string, in any) T {
	t.Helper()
	code, data := a.do(token, method, path, in)
	var out T
	if code != http.StatusOK || json.Unmarshal([]byte(data), &out) != nil {
		t.Fatalf("%s %s: %d %s", method, path, code, data)
	}
	return out
}

func reviewOpen(t *testing.T, a *apiCaller, worker Session, token string) ProjectTask {
	t.Helper()
	return reviewAPI[ProjectTask](t, a, token, "POST", "/sessions/"+worker.ID+"/project-tasks", nil)
}

func reviewQueue(t *testing.T, a *apiCaller, token string, parent ProjectTask, operation, tool, target string) Task {
	t.Helper()
	return reviewAPI[Task](t, a, token, "POST", "/project-tasks/"+parent.ID+"/actions",
		map[string]any{"operation": operation, "action": ProjectAction{Tool: tool, Target: target}})
}

func reviewCard(t *testing.T, a *apiCaller, parent ProjectTask) ActionRequest {
	t.Helper()
	for _, card := range reviewAPI[[]ActionRequest](t, a, a.owner, "GET", "/requests", nil) {
		if card.Kind == ActProjectReview && card.Target == parent.ID {
			return card
		}
	}
	t.Fatalf("no read review for %s", parent.ID)
	return ActionRequest{}
}

func reviewDecision(card ActionRequest, remember string) ProjectReviewDecision {
	in := ProjectReviewDecision{}
	for _, m := range card.Members {
		in.Members = append(in.Members, m.ID)
		if m.Target == remember {
			in.Remember = m.ID
		}
	}
	return in
}

func reviewPath(card ActionRequest, verb string) string {
	return "/project-permissions/reviews/" + card.ID + "/" + verb
}

func reviewWorker(t *testing.T, s *Server, dir, name string) Session {
	t.Helper()
	worker, err := s.startProjectWorker(dir, name, "", luiz)
	if err != nil {
		t.Fatal(err)
	}
	return worker
}

func assertReviewedRead(t *testing.T, a *apiCaller, job Task, status, reply string) {
	t.Helper()
	got := reviewAPI[Task](t, a, a.owner, "GET", "/project-actions/"+job.ID, nil)
	if got.Status != status || got.Reply != reply {
		t.Fatalf("job %s: status %s, result %q, note %q", job.ID, got.Status, got.Reply, got.Note)
	}
}

func TestProjectReviewAndRememberThroughAPI(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	worker := reviewWorker(t, s, dir, "docs")
	parent := reviewOpen(t, a, worker, a.main)
	if parent.ID == "" || parent.Worker != worker.ID || parent.Status != TaskWaiting || parent.Expires.IsZero() {
		t.Fatalf("open task: %+v", parent)
	}
	for _, name := range []string{"first.txt", "second.txt", "cleanup.txt"} {
		fixtureFile(t, dir, name, "private fixture "+name)
		projectRule(t, s, dir, "read", name)
	}
	projectRule(t, s, dir, "remove", "cleanup.txt")

	first := reviewQueue(t, a, a.main, parent, "first", "read", "first.txt")
	second := reviewQueue(t, a, a.main, parent, "second", "read", "second.txt")
	remove := reviewQueue(t, a, a.main, parent, "cleanup", "remove", "cleanup.txt")
	tick(s)
	assertReviewedRead(t, a, first, TaskWaiting, "")
	assertReviewedRead(t, a, second, TaskWaiting, "")
	assertReviewedRead(t, a, remove, TaskWaiting, "")

	card := reviewCard(t, a, parent)
	if len(card.Members) != 2 || card.Expires == nil || !card.Expires.Equal(parent.Expires) {
		t.Fatalf("wrong group: %+v", card)
	}
	for _, target := range []string{"first.txt", "second.txt"} {
		if !slices.ContainsFunc(card.Members, func(m ProjectReviewAction) bool { return m.Tool == "read" && m.Target == target }) {
			t.Fatalf("review omitted %s: %+v", target, card)
		}
	}
	decision := reviewDecision(card, "first.txt")
	var removal ActionRequest
	for _, r := range reviewAPI[[]ActionRequest](t, a, a.owner, "GET", "/requests", nil) {
		if r.Kind == ActProjectPermission {
			removal = r
		}
	}
	if removal.ID == "" || removal.Target != "cleanup.txt" {
		t.Fatal("removal must have its own request")
	}
	for _, path := range []string{"/requests/" + removal.ID + "/approve?voice=true", "/requests/" + card.Members[0].ID + "/approve"} {
		if code, _ := a.do(a.owner, "POST", path, nil); code == http.StatusOK {
			t.Fatalf("bypassed project review through %s", path)
		}
	}
	if code, _ := a.do(a.main, "POST", reviewPath(card, "approve"), decision); code != http.StatusForbidden {
		t.Fatalf("Main could answer the project review: %d", code)
	}
	if code, _ := a.do(a.main, "GET", "/project-permissions/grants", nil); code != http.StatusForbidden {
		t.Fatalf("Main could read the owner grants: %d", code)
	}
	if _, data := a.do(a.main, "GET", "/requests", nil); strings.Contains(data, "first.txt") || strings.Contains(data, card.ID) {
		t.Fatalf("the owner review reached Main: %s", data)
	}
	for _, bad := range []ProjectReviewDecision{
		{Members: decision.Members[:1]},
		{Members: []string{decision.Members[1], decision.Members[0]}},
		{Members: decision.Members, Remember: removal.ID},
	} {
		if code, _ := a.do(a.owner, "POST", reviewPath(card, "approve"), bad); code == http.StatusOK {
			t.Fatalf("accepted an unreviewed decision %+v", bad)
		}
	}
	reviewAPI[ActionRequest](t, a, a.owner, "POST", reviewPath(card, "approve"), decision)
	assertReviewedRead(t, a, first, TaskDone, "private fixture first.txt")
	assertReviewedRead(t, a, second, TaskDone, "private fixture second.txt")
	assertReviewedRead(t, a, remove, TaskWaiting, "")
	if code, _ := a.do(a.owner, "POST", reviewPath(card, "approve"), decision); code == http.StatusOK {
		t.Fatal("review replay was accepted")
	}
	reviewAPI[ActionRequest](t, a, a.owner, "POST", "/requests/"+removal.ID+"/approve", nil)
	if _, err := os.Stat(filepath.Join(dir, "cleanup.txt")); !os.IsNotExist(err) {
		t.Fatalf("individual removal: %v", err)
	}

	grants := reviewAPI[[]ProjectGrant](t, a, a.owner, "GET", "/project-permissions/grants", nil)
	if len(grants) != 1 || grants[0].Target != "first.txt" || grants[0].Task != parent.ID || grants[0].Worker != worker.ID ||
		!grants[0].Expires.Equal(parent.Expires) {
		t.Fatalf("wrong remembered permissions: %+v", grants)
	}
	if duplicate := reviewQueue(t, a, a.main, parent, "first", "read", "first.txt"); duplicate.ID != first.ID {
		t.Fatalf("lost-response retry queued duplicate action: %+v", duplicate)
	}
	repeat := reviewQueue(t, a, a.main, parent, "first-repeat", "read", "first.txt")
	unremembered := reviewQueue(t, a, a.main, parent, "second-repeat", "read", "second.txt")
	fixtureFile(t, dir, "cleanup.txt", "private fixture cleanup.txt")
	newRemoval := reviewQueue(t, a, a.main, parent, "cleanup-again", "remove", "cleanup.txt")
	tick(s)
	assertReviewedRead(t, a, repeat, TaskDone, "private fixture first.txt")
	assertReviewedRead(t, a, unremembered, TaskWaiting, "")
	assertReviewedRead(t, a, newRemoval, TaskWaiting, "")

	// A queued read must encounter revocation before consuming the grant.
	revoked := reviewQueue(t, a, a.main, parent, "after-revoke", "read", "first.txt")
	reviewAPI[map[string]bool](t, a, a.owner, "DELETE", "/project-permissions/grants/"+grants[0].ID, nil)
	tick(s)
	assertReviewedRead(t, a, revoked, TaskWaiting, "")
	deny := reviewCard(t, a, parent)
	reviewAPI[ActionRequest](t, a, a.owner, "POST", reviewPath(deny, "deny"), reviewDecision(deny, ""))
	assertReviewedRead(t, a, revoked, TaskFailed, "")
	assertReviewedRead(t, a, unremembered, TaskFailed, "")
	assertReviewedRead(t, a, newRemoval, TaskWaiting, "")

	perAction := map[string]string{first.ID: "approve", second.ID: "approve", repeat.ID: "approve.remembered",
		revoked.ID: "deny", unremembered.ID: "deny"}
	for _, row := range readPermissionAudit(t, s) {
		if decision := perAction[row.Task]; row.Decision == decision && decision != "" {
			if row.Parent != parent.ID || row.Worker != worker.ID || row.Review == "" || row.Rule == "" ||
				row.Decision != "approve.remembered" && row.Actor != "owner" {
				t.Fatalf("incomplete individual decision: %+v", row)
			}
			delete(perAction, row.Task)
		}
	}
	if len(perAction) != 0 {
		t.Fatalf("missing individual decisions: %+v", perAction)
	}
	events, err := os.ReadFile(s.cfg.eventsPath())
	if err != nil || strings.Contains(string(events), "private fixture") {
		t.Fatalf("approved file contents crossed the request event boundary: %v", err)
	}
}

func TestProjectReviewRejectsStaleListAndAlteredFiles(t *testing.T) {
	s, _, dir := projectFixture(t)
	a := newAPICaller(t, s)
	parent := reviewOpen(t, a, reviewWorker(t, s, dir, "docs"), a.main)
	for _, target := range []string{"one.txt", "two.txt"} {
		fixtureFile(t, dir, target, "unchanged")
		projectRule(t, s, dir, "read", target)
	}
	one := reviewQueue(t, a, a.main, parent, "one", "read", "one.txt")
	tick(s)
	old := reviewCard(t, a, parent)
	two := reviewQueue(t, a, a.main, parent, "two", "read", "two.txt")
	tick(s)
	if code, _ := a.do(a.owner, "POST", reviewPath(old, "approve"), reviewDecision(old, "one.txt")); code == http.StatusOK {
		t.Fatal("accepted an out-of-date group")
	}
	current := reviewCard(t, a, parent)
	fixtureFile(t, dir, "two.txt", "replaced while review open")
	if code, _ := a.do(a.owner, "POST", reviewPath(current, "approve"), reviewDecision(current, "one.txt")); code == http.StatusOK {
		t.Fatal("accepted changed file contents")
	}
	assertReviewedRead(t, a, one, TaskFailed, "")
	assertReviewedRead(t, a, two, TaskFailed, "")
	if grants := reviewAPI[[]ProjectGrant](t, a, a.owner, "GET", "/project-permissions/grants", nil); len(grants) != 0 {
		t.Fatalf("a stale group issued a grant: %+v", grants)
	}
	for _, task := range []Task{one, two} {
		if !slices.ContainsFunc(readPermissionAudit(t, s), func(row projectAudit) bool {
			return row.Task == task.ID && row.Decision == "block" && row.Review == current.ID
		}) {
			t.Fatalf("no stale audit for %s", task.ID)
		}
	}
}

func TestProjectReviewScopeIsolationAndTaskEnd(t *testing.T) {
	for _, ending := range []string{"finish", "cancel", "expiry", "worker-stop", "restart"} {
		t.Run(ending, func(t *testing.T) {
			s, _, dir := projectFixture(t)
			now := time.Now()
			s.clock = func() time.Time { return now }
			a := newAPICaller(t, s)
			worker := reviewWorker(t, s, dir, "docs")
			parent := reviewOpen(t, a, worker, a.main)
			sameWorker := reviewOpen(t, a, worker, a.main)
			otherWorker := reviewOpen(t, a, reviewWorker(t, s, dir, "another-docs"), a.main)
			otherDir := filepath.Join(filepath.Dir(dir), "other")
			fixtureFile(t, otherDir, "shared.txt", "other project")
			projectRule(t, s, otherDir, "read", "shared.txt")
			otherProject := reviewOpen(t, a, reviewWorker(t, s, otherDir, "other-project"), a.main)
			anotherMain, _, err := s.cfg.Auth.Issue("another main", auth.Main)
			if err != nil {
				t.Fatal(err)
			}
			fixtureFile(t, dir, "shared.txt", "same project")
			projectRule(t, s, dir, "read", "shared.txt")
			jobPath := "/project-tasks/" + parent.ID + "/actions"
			in := map[string]any{"operation": "actor", "action": ProjectAction{Tool: "read", Target: "shared.txt"}}
			for _, token := range []string{anotherMain, a.owner, a.agent} {
				if code, _ := a.do(token, "POST", jobPath, in); code == http.StatusOK {
					t.Fatal("different actor admitted to project task")
				}
			}
			original := reviewQueue(t, a, a.main, parent, "original", "read", "shared.txt")
			tick(s)
			card := reviewCard(t, a, parent)
			reviewAPI[ActionRequest](t, a, a.owner, "POST", reviewPath(card, "approve"), reviewDecision(card, "shared.txt"))
			assertReviewedRead(t, a, original, TaskDone, "same project")
			for _, p := range []ProjectTask{sameWorker, otherWorker, otherProject} {
				job := reviewQueue(t, a, a.main, p, "original", "read", "shared.txt")
				tick(s)
				assertReviewedRead(t, a, job, TaskWaiting, "")
				if got := reviewCard(t, a, p); len(got.Members) != 1 || got.Target == parent.ID {
					t.Fatalf("merged another task or worker: %+v", got)
				}
			}
			queued := reviewQueue(t, a, a.main, parent, "just-before-end", "read", "shared.txt")
			switch ending {
			case "finish":
				reviewAPI[ProjectTask](t, a, a.main, "POST", "/project-tasks/"+parent.ID+"/finish", nil)
			case "cancel":
				reviewAPI[Task](t, a, a.owner, "POST", "/tasks/"+parent.ID+"/cancel", nil)
			case "expiry":
				now = parent.Expires
			case "worker-stop":
				reviewAPI[map[string]bool](t, a, a.owner, "DELETE", "/sessions/"+worker.ID, nil)
			case "restart":
				reopened, err := New(s.cfg)
				if err != nil {
					t.Fatal(err)
				}
				s, a.s = reopened, reopened
			}
			tick(s)
			assertReviewedRead(t, a, queued, TaskFailed, "")
			if _, data := a.do(a.main, "POST", jobPath, in); !strings.Contains(data, "parent project task is unavailable") &&
				!strings.Contains(data, "worker is unavailable") {
				t.Fatalf("submitted new action after end: %s", data)
			}
			if len(s.projectGrants) != 0 {
				t.Fatal("grant survived end of project task")
			}
		})
	}
}

func TestProjectReviewCurrentBoundaryAndStandingRule(t *testing.T) {
	for _, changed := range []string{"file", "workspace", "standing-rule"} {
		t.Run(changed, func(t *testing.T) {
			s, _, dir := projectFixture(t)
			a := newAPICaller(t, s)
			parent := reviewOpen(t, a, reviewWorker(t, s, dir, "docs"), a.main)
			fixtureFile(t, dir, "notes.txt", "original")
			rule := projectRule(t, s, dir, "read", "notes.txt")
			job := reviewQueue(t, a, a.main, parent, "before-change", "read", "notes.txt")
			tick(s)
			card := reviewCard(t, a, parent)
			reviewAPI[ActionRequest](t, a, a.owner, "POST", reviewPath(card, "approve"), reviewDecision(card, "notes.txt"))
			assertReviewedRead(t, a, job, TaskDone, "original")

			pending := reviewQueue(t, a, a.main, parent, "after-change", "read", "notes.txt")
			switch changed {
			case "file":
				fixtureFile(t, dir, "notes.txt", "revised contents")
			case "workspace":
				if err := os.Rename(dir, dir+"-old"); err != nil {
					t.Fatal(err)
				}
				fixtureFile(t, dir, "notes.txt", "original")
			case "standing-rule":
				if _, err := s.SetProjectRule(rule, true, luiz); err != nil {
					t.Fatal(err)
				}
				projectRule(t, s, dir, "read", "notes.txt")
			}

			tick(s)
			if changed == "workspace" {
				assertReviewedRead(t, a, pending, TaskFailed, "")
			} else {
				assertReviewedRead(t, a, pending, TaskWaiting, "")
				card = reviewCard(t, a, parent)
				if len(card.Members) != 1 || card.Members[0].Target != "notes.txt" {
					t.Fatalf("expected a fresh read review after the %s changed: %+v", changed, card)
				}
			}
			if grants := reviewAPI[[]ProjectGrant](t, a, a.owner, "GET", "/project-permissions/grants", nil); len(grants) != 0 {
				t.Fatalf("remembered approval survived change in %s: %+v", changed, grants)
			}
		})
	}
}
