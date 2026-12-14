package machines

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"switchboard/internal/fsutil"
)

// Enrollment is the immutable decision shown to the owner. Never include
// paths to setup identities, even for legacy machines.
type Enrollment struct {
	AddRequest
	ID, Address, HostKey, Fingerprint, Rule string
	Server, CA, Signer, SetupFingerprint    string
	Previous                                string
	Actor                                   string
	Deadline                                time.Time
	startedAt                               time.Time
	applying, consumed                      bool
}

const EnrollmentWindow = 10 * time.Minute

var changedTarget = errors.New("SSH enrollment details changed. Confirm the target again")
var expiredApproval = errors.New("SSH enrollment approval expired. Confirm the target again")

func snapshot(mm *Machine) string {
	if mm == nil {
		return ""
	}
	b, _ := json.Marshal(mm)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (m *Manager) PrepareEnrollment(ctx context.Context, in AddRequest, main bool) (Enrollment, error) {
	var e Enrollment
	ca := m.cfg.Credentials
	if ca == nil {
		return e, errNeedsSetup
	}
	if in.Key != "" || in.JournalCap < 0 {
		return e, errors.New("setup credentials are not accepted here")
	}
	mm := Machine{Name: in.Name, Host: in.Host, User: in.User, Port: in.Port, Roots: in.Roots}
	if err := validate(&mm); err != nil {
		return e, err
	}
	for _, root := range mm.Roots {
		if strings.ContainsAny(root, "\r\t") || len(root) > 1024 {
			return e, errors.New("invalid enrollment root")
		}
	}
	in.Port, in.Roots = mm.Port, mm.Roots
	prev, exists := m.machineCopy(mm.Name)
	if exists {
		if !prev.needsSetup() {
			return e, errors.New("machine already enrolled")
		}
		if prev.Host != mm.Host || prev.User != mm.User || prev.Port != mm.Port {
			return e, changedTarget
		}
		if len(in.Roots) == 0 {
			in.Roots = prev.Roots
		}
		if in.JournalCap == 0 {
			in.JournalCap = prev.JournalCap
		}
		e.Previous = snapshot(&prev)
	}
	st, err := ca.Status()
	if err != nil || !ca.Signer(st.Device) {
		return e, errors.New("confirm the signing phone first")
	}
	if main {
		e.SetupFingerprint, err = setupFingerprint(m.cfg.SetupKey, m.cfg.SetupAgent)
		if err != nil {
			return e, err
		}
	} else if _, err = ca.Current(st.Server, st.Fingerprint); err != nil {
		return e, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, strings.Trim(in.Host, "[]"))
	if err != nil || len(ips) == 0 {
		return e, errors.New("could not resolve SSH destination")
	}
	e.Address = ips[0].String()
	key, err := Keyscan(ctx, e.Address, in.Port)
	if err != nil || key.Fingerprint() == "" {
		return e, errors.New("could not obtain SSH host key")
	}
	if exists && prev.HostKey != "" && prev.HostKey != key.String() {
		return e, changedTarget
	}
	e.ID = rand.Text()
	e.AddRequest = in
	e.HostKey, e.Fingerprint = key.String(), key.Fingerprint()
	e.Server, e.CA, e.Signer, e.Rule = st.Server, st.Fingerprint, st.Device, st.AccountRule()
	return e, nil
}

func (e Enrollment) Detail() string {
	return fmt.Sprintf("Main session requests continuing SSH access for %s.\nAccount %s@%s (%s), port %d\nRoots %q\nHost %s\nPhone CA %s\nSetup identity %s\nCompare the host fingerprint independently. Approval lasts 10 minutes. Add this authorized_keys entry:\n%s switchboard-%s", e.Name, e.User, e.Host, e.Address, e.Port, e.Roots, e.Fingerprint, e.CA, e.SetupFingerprint, e.Rule, e.ID)
}

func (m *Manager) audit(e Enrollment, stage string) error {
	return m.cfg.Credentials.RecordMachine(stage, e.Actor, e.ID, e.Name, e.User+"@"+e.Host, e.Fingerprint, e.SetupFingerprint)
}

func (m *Manager) validEnrollment(e Enrollment) error {
	ca := m.cfg.Credentials
	if !ca.Now().Before(e.Deadline) {
		return expiredApproval
	}
	if !ca.Signer(e.Signer) {
		return changedTarget
	}
	_, err := ca.Current(e.Server, e.CA)
	return err
}

// Re-resolve and re-scan before allowing setup. Both logins use the
// confirmed address and alias, even if DNS subsequently changes.
func (m *Manager) authorize(ctx context.Context, e Enrollment, main bool) error {
	if err := m.validEnrollment(e); err != nil {
		return err
	}
	fresh, err := m.PrepareEnrollment(ctx, e.AddRequest, main)
	if err != nil {
		return err
	}
	fresh.ID, fresh.Deadline, fresh.Actor = e.ID, e.Deadline, e.Actor
	if !reflect.DeepEqual(fresh, e) {
		return changedTarget
	}
	if err = m.validEnrollment(e); err != nil {
		return err
	}
	return m.audit(e, "enrollment confirmed")
}

func (m *Manager) EnrollApproved(e Enrollment) error {
	if e.Actor != e.Signer || e.SetupFingerprint == "" {
		return changedTarget
	}
	ctx, cancel := context.WithTimeout(context.Background(), EnrollmentWindow+30*time.Second)
	defer cancel()
	if err := m.authorize(ctx, e, true); err != nil {
		return err
	}
	err := e.setup(ctx, m.cfg.SetupKey, m.cfg.SetupAgent, func() error {
		return m.beforeMutation(e)
	}, func(added bool) error {
		return m.verifyAndCommit(ctx, e, added)
	})
	if err != nil {
		_ = m.audit(e, "enrollment failed")
		if !errors.Is(err, ErrTrustUncertain) {
			m.clearWarning(e)
		}
	}
	return err
}

// Owner CLI setup stays on the CLI's terminal. Only the server can verify
// and publish the staged candidate. A resolution request serializes with
// commit and cancels a still-pending ID, fencing a delayed POST.
func (m *Manager) StageOwner(ctx context.Context, in AddRequest, actor string) (Enrollment, error) {
	e, err := m.PrepareEnrollment(ctx, in, false)
	if err != nil {
		return e, err
	}
	e.Actor = actor
	m.enrollmentMu.Lock()
	defer m.enrollmentMu.Unlock()
	if m.staged == nil {
		m.staged = map[string]Enrollment{}
	}
	for id, p := range m.staged {
		if !m.cfg.Credentials.Now().Before(p.Deadline) {
			delete(m.staged, id)
		}
	}
	e.Deadline = m.cfg.Credentials.Now().Add(EnrollmentWindow)
	m.staged[e.ID] = e
	return e, nil
}

func (m *Manager) OwnerDecision(ctx context.Context, id, actor, op, fp string, added bool) (bool, error) {
	m.enrollmentMu.Lock()
	defer m.enrollmentMu.Unlock()
	e, ok := m.staged[id]
	if op == "resolve" {
		if ok && e.Actor == actor {
			e.applying = false
			e.consumed = true
			e.startedAt = time.Time{}
			m.staged[id] = e
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, mm := range m.all {
			if id != "" && mm.EnrollmentID == id {
				return true, nil
			}
		}
		return false, nil
	}
	if !ok || actor != e.Actor {
		return false, changedTarget
	}
	switch op {
	case "confirm":
		if fp != e.Fingerprint || !e.startedAt.IsZero() || e.consumed {
			return false, changedTarget
		}
		e.Deadline = m.cfg.Credentials.Now().Add(EnrollmentWindow)
		if err := m.authorize(ctx, e, false); err != nil {
			return false, err
		}
		e.startedAt = m.cfg.Credentials.Now()
		m.staged[id] = e
		return false, nil
	case "apply":
		if e.startedAt.IsZero() || e.applying {
			return false, changedTarget
		}
		if err := m.beforeMutation(e); err != nil {
			return false, err
		}
		e.applying = true
		e.consumed = true
		m.staged[id] = e
		return false, nil
	case "rollback":
		delete(m.staged, id)
		m.clearWarning(e)
		return false, m.audit(e, "setup cancelled or rolled back")
	case "commit":
		if !e.applying {
			return false, changedTarget
		}
		e.applying = false
		e.startedAt = time.Time{}
		m.staged[id] = e
		err := m.verifyAndCommit(ctx, e, added)
		if err == nil {
			delete(m.staged, id)
		}
		return err == nil, err
	}
	return false, changedTarget
}

func (m *Manager) verifyAndCommit(ctx context.Context, e Enrollment, added bool) error {
	if err := m.validEnrollment(e); err != nil {
		return err
	}
	pin, cleanup, err := e.pin()
	if err != nil {
		return err
	}
	defer cleanup()
	mm := Machine{Name: e.Name, User: e.User, Host: e.Address, Port: e.Port, SSHServer: e.Server, SSHCA: e.CA}
	tr, err := m.transport(mm)
	if err != nil {
		return err
	}
	if ssh, ok := tr.(SSH); ok {
		ssh.KnownHosts, ssh.independent = pin, true
		tr = ssh
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := tr.Shell(ctx, `id -un && uname -sm && printf '%s\n' "$HOME"`)
	user, info, ok := strings.Cut(string(out), "\n")
	if err != nil || !ok || user != e.User {
		return errors.New("independent SSH certificate login failed. Check the account, pin and account-level CA trust")
	}
	osName, arch, _, err := parseUname(info)
	if err != nil {
		return errors.New("unsupported target OS or architecture")
	}
	if ssh, ok := tr.(SSH); ok {
		if err = ssh.valid(); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	old := m.all[e.Name]
	if snapshot(old) != e.Previous {
		m.mu.Unlock()
		return changedTarget
	}
	if err = m.validEnrollment(e); err != nil {
		m.mu.Unlock()
		return err
	}
	if old != nil {
		mm = *old
	}
	mm.Host, mm.HostKey, mm.Fingerprint = e.Host, e.HostKey, e.Fingerprint
	mm.SSHServer, mm.SSHCA, mm.EnrollmentID, mm.OwnRule = e.Server, e.CA, e.ID, added
	mm.Key, mm.KeyDefault, mm.PendingKey, mm.PendingFingerprint = "", false, "", ""
	mm.Roots, mm.JournalCap, mm.OS, mm.Arch = e.Roots, e.JournalCap, osName, arch
	if old == nil {
		mm.Added = m.cfg.Credentials.Now()
	}
	m.all[e.Name] = &mm
	err = m.st.save(m.all)
	if err != nil {
		if old == nil {
			delete(m.all, e.Name)
		} else {
			m.all[e.Name] = old
		}
	}
	m.mu.Unlock()
	if err != nil {
		return errors.New("could not save SSH enrollment")
	}
	m.clearWarning(e)
	_ = m.audit(e, "enrolled")
	m.reconnect(e.Name)
	if sink := m.sinkOf(); sink != nil {
		sink.MachineEvent(e.Name, "added", e.Name+": SSH certificate login verified")
	}
	return nil
}

// Only recovery instructions are journaled. An interrupted setup must
// never cause the manager to try the setup login again on restart.
func (m *Manager) warningPath(e Enrollment) string {
	return filepath.Join(m.cfg.StateDir, "ssh", "enrollments", e.ID)
}

func (m *Manager) beforeMutation(e Enrollment) error {
	if err := m.validEnrollment(e); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if snapshot(m.all[e.Name]) != e.Previous {
		return changedTarget
	}
	if m.applying == nil {
		m.applying = map[string]Enrollment{}
	}
	for id, p := range m.applying {
		if !m.cfg.Credentials.Now().Before(p.Deadline) {
			delete(m.applying, id)
			continue
		}
		if p.Name == e.Name || (p.HostKey == e.HostKey && p.User == e.User) {
			return errors.New("SSH enrollment already in progress")
		}
	}
	if err := m.audit(e, "installing account rule"); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(m.warningPath(e), []byte(e.Warning())); err != nil {
		return err
	}
	if err := m.validEnrollment(e); err != nil {
		return err
	}
	m.applying[e.ID] = e
	return nil
}

func (m *Manager) clearWarning(e Enrollment) {
	m.mu.Lock()
	delete(m.applying, e.ID)
	m.mu.Unlock()
	if err := os.Remove(m.warningPath(e)); err != nil && !os.IsNotExist(err) {
		m.logf("cannot clear enrollment recovery notice for %s", e.Name)
	}
}

func (m *Manager) reportInterrupted() {
	dir := filepath.Join(m.cfg.StateDir, "ssh", "enrollments")
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		m.mu.Lock()
		committed := false
		for _, mm := range m.all {
			if mm.EnrollmentID == entry.Name() {
				committed = true
				break
			}
		}
		m.mu.Unlock()
		if committed {
			continue
		}
		if msg, err := os.ReadFile(filepath.Join(dir, entry.Name())); err == nil {
			m.logf("%s", msg)
		}
	}
}

// Local removal has already committed. Use the old pin and certificate
// independently, never setup credentials. Leave a notice if unreachable.
func (m *Manager) removeTrust(mm Machine) {
	e := Enrollment{ID: mm.EnrollmentID, AddRequest: AddRequest{Name: mm.Name, Host: mm.Host, User: mm.User, Port: mm.Port}, HostKey: mm.HostKey, Fingerprint: mm.Fingerprint, Actor: "owner"}
	if filepath.Base(e.ID) != e.ID || e.ID == "." || e.ID == ".." {
		return
	}
	ca := m.cfg.Credentials
	if ca != nil {
		_ = m.audit(e, "revoking account rule")
		_ = fsutil.WriteFileAtomic(m.warningPath(e), []byte(e.Warning()))
		if m.revokeRule(mm, e) == nil {
			m.clearWarning(e)
			_ = m.audit(e, "revoked account rule")
			return
		}
		_ = m.audit(e, "revocation unconfirmed")
	}
	m.logf("%s", e.Warning())
	if sink := m.sinkOf(); sink != nil {
		sink.MachineEvent(mm.Name, "cleanup", e.Warning())
	}
}

func (m *Manager) revokeRule(mm Machine, e Enrollment) error {
	st, err := m.cfg.Credentials.Status()
	if err != nil || st.Fingerprint != mm.SSHCA || st.Server != mm.SSHServer {
		return changedTarget
	}
	tr, err := m.transport(mm)
	if err != nil {
		return err
	}
	pin, cleanup, err := e.pin()
	if err != nil {
		return err
	}
	defer cleanup()
	if ssh, ok := tr.(SSH); ok {
		ssh.KnownHosts, ssh.independent = pin, true
		tr = ssh
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, err = tr.Shell(ctx, ShellJoin([]string{"sh", "-c", trustScript, "setup", st.AccountRule(), "switchboard-" + e.ID, "remove"}))
	return err
}
