package server

import (
	"archive/tar"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The image ID is checked against the pinned Go image before dispatch. It is
// pulled by the owner, never by an action or as an implicit fallback.
const projectGoImage = "golang@sha256:820153096fda4de6ac1b7194d12e416b7dd8f4e9a33d17e0345b111b945162d8"
const projectGoScript = `set -eu
umask 077
mkdir /tmp/work
tar -xf - -C /tmp/work
cd /tmp/work
case "$1" in
  test) exec /usr/bin/timeout --signal=KILL 90 /usr/local/go/bin/go test -json -count=1 "$2";;
  build) exec /usr/bin/timeout --signal=KILL 90 /usr/local/go/bin/go build -o /tmp/artifacts/ "$2";;
esac
exit 1`

var projectGoEnv = []string{
	"HOME=/tmp", "GOCACHE=/tmp/go-cache", "GOMODCACHE=/tmp/go-mod", "CGO_ENABLED=0",
	"GOTOOLCHAIN=local", "GOENV=off", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off",
	"GOLANG_VERSION=1.27.2", "GOPATH=/go",
	"PATH=/go/bin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
}

var dockerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (s *Server) executeProjectGo(t *Task, where projectLocation, a ProjectAction, initialRule string) {
	defer func() {
		s.mu.Lock()
		s.projectGoRunning = false
		s.mu.Unlock()
	}()
	fail := func(reason string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if t.Status == TaskRunning {
			s.rejectProjectTaskLocked(t, where, reason)
			s.saveLocked()
		}
	}
	s.mu.Lock()
	inputs, err := s.projectSnapshotInputsLocked(where)
	s.mu.Unlock()
	if err != nil {
		fail(err.Error())
		return
	}
	bundle, err := projectArchive(where.dir, inputs)
	if err != nil {
		fail(err.Error())
		return
	}
	defer bundle.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := prepareProjectContainer(ctx, a)
	if err != nil {
		fail(err.Error())
		return
	}
	defer container.remove()

	s.mu.Lock()
	if t.Status != TaskRunning {
		s.mu.Unlock()
		return
	}
	current, err := s.projectWhereLocked(t)
	if err != nil || current != where {
		s.rejectProjectTaskLocked(t, where, "the project changed before the isolated action could start")
		s.saveLocked()
		s.mu.Unlock()
		return
	}
	rule, err := s.matchProjectRuleLocked(where, a)
	if err != nil {
		s.rejectProjectTaskLocked(t, where, err.Error())
		s.saveLocked()
		s.mu.Unlock()
		return
	}
	currentInputs, err := s.projectSnapshotInputsLocked(where)
	if err != nil || rule.ID != initialRule || !maps.Equal(inputs, currentInputs) {
		s.rejectProjectTaskLocked(t, where, "the project or snapshot rules changed before execution")
		s.saveLocked()
		s.mu.Unlock()
		return
	}
	if !s.allowProjectTaskLocked(t, where, rule) {
		s.saveLocked()
		s.mu.Unlock()
		return
	}
	cmd := container.command(ctx, "start", "--attach", "--interactive", container.id)
	cmd.Stdin = bundle
	// The workspace can execute arbitrary project code. Its output (including
	// intentionally printed file contents or environment) stays out of the
	// terminal, cards, audit, Docker log, and Main's replies.
	var output io.ReadCloser
	if a.Tool == "go.test" {
		output, err = cmd.StdoutPipe()
	}
	if err == nil {
		err = cmd.Start()
	}
	s.mu.Unlock()
	var attempted bool
	if err == nil {
		if output != nil {
			attempted = sawProjectTest(output)
			_ = output.Close()
		}
		err = cmd.Wait()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Status == TaskRunning {
		if err != nil {
			err = errors.New("the isolated " + a.Tool + " failed or timed out")
		} else if a.Tool == "go.test" && !attempted {
			err = errors.New("the isolated Go run reported zero executed tests")
		}
		s.finishProjectOperationLocked(t, "Passed "+a.Tool+" for "+a.Target+".", err)
		s.saveLocked()
	}
}

// Only retain whether Go reported a named test run. The runner's raw
// stdout never enters task state, logs, prompts or its API reply.
func sawProjectTest(output io.Reader) bool {
	sc := bufio.NewScanner(output)
	sc.Buffer(make([]byte, 32<<10), 1<<20)
	ran := false
	for sc.Scan() {
		var event struct{ Action, Test string }
		if json.Unmarshal(sc.Bytes(), &event) == nil && event.Action == "run" && event.Test != "" {
			ran = true
		}
	}
	return ran && sc.Err() == nil
}

func (s *Server) projectSnapshotInputsLocked(where projectLocation) (map[string]string, error) {
	rules, err := s.projectRulesLocked()
	if err != nil {
		return nil, err
	}
	inputs := map[string]string{}
	for _, rule := range rules {
		if rule.Project == where.project && rule.Tool == "read" && validProjectTarget(rule.Tool, rule.Target) {
			inputs[rule.Target] = rule.ID
		}
	}
	if len(inputs) == 0 || len(inputs) > 10000 {
		return nil, errors.New("the offline Go action needs between one and 10000 approved file inputs")
	}
	return inputs, nil
}

func projectArchive(path string, inputs map[string]string) (*os.File, error) {
	root, err := openVerifiedProject(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	bundle, err := os.CreateTemp("", "switchboard-project-*.tar")
	if err != nil {
		return nil, errors.New("the private project snapshot could not be created")
	}
	// Keep only the open descriptor. A crash cannot leave a named archive.
	if err := os.Remove(bundle.Name()); err != nil {
		bundle.Close()
		return nil, errors.New("the private project snapshot could not be unlinked")
	}
	w := tar.NewWriter(bundle)
	var size int
	for path := range inputs {
		const unavailable = "an approved snapshot input is missing, unreadable, linked or protected"
		if !validProjectTarget("read", path) {
			bundle.Close()
			return nil, errors.New(unavailable)
		}
		parent, filename, err := openProjectParent(root, path)
		if err != nil {
			bundle.Close()
			return nil, errors.New(unavailable)
		}
		data, _, err := readProjectFile(parent, filename)
		parent.Close()
		if err != nil || !exportableProjectFile(data) {
			bundle.Close()
			return nil, errors.New(unavailable)
		}
		size += len(data)
		if size > 32<<20 || w.WriteHeader(&tar.Header{Name: path, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}) != nil {
			bundle.Close()
			return nil, errors.New("the private project snapshot exceeds its file or size limits")
		}
		if _, err := w.Write(data); err != nil {
			bundle.Close()
			return nil, errors.New("the private project snapshot could not be written")
		}
	}
	closeErr := w.Close()
	_, seekErr := bundle.Seek(0, io.SeekStart)
	if closeErr != nil || seekErr != nil {
		bundle.Close()
		return nil, errors.New("the private project snapshot could not be opened")
	}
	return bundle, nil
}

type projectContainer struct {
	host string
	id   string
}

func localProjectDocker(ctx context.Context) (projectContainer, error) {
	endpoint := os.Getenv("DOCKER_HOST")
	if endpoint == "" {
		out, err := exec.CommandContext(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}").Output()
		if err != nil {
			return projectContainer{}, errors.New("the isolated Go worker needs a local Docker daemon")
		}
		endpoint = strings.TrimSpace(string(out))
	}
	path, ok := strings.CutPrefix(endpoint, "unix://")
	if !ok || !filepath.IsAbs(path) {
		return projectContainer{}, errors.New("the isolated Go worker needs a local Docker socket")
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode()&os.ModeSocket == 0 {
		return projectContainer{}, errors.New("the local Docker socket is unavailable")
	}
	return projectContainer{host: endpoint}, nil
}

func (c projectContainer) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host", c.host}, args...)...)
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "DOCKER_CONTEXT=") && !strings.HasPrefix(env, "DOCKER_HOST=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	return cmd
}

func prepareProjectContainer(ctx context.Context, a ProjectAction) (projectContainer, error) {
	const isolationErr = "the local Docker runtime could not verify the isolated Go worker"
	c, err := localProjectDocker(ctx)
	if err != nil {
		return projectContainer{}, err
	}
	out, err := c.command(ctx, "image", "inspect", "--format", "{{.Id}}", projectGoImage).Output()
	if err != nil {
		return projectContainer{}, errors.New("the isolated Go worker image is unavailable; Luiz can install the pinned image described in docs/security.md")
	}
	image := strings.TrimSpace(string(out))
	if hash, ok := strings.CutPrefix(image, "sha256:"); !ok || !dockerID.MatchString(hash) {
		return projectContainer{}, errors.New(isolationErr)
	}
	op := strings.TrimPrefix(a.Tool, "go.")
	target := "./..."
	if a.Target != "." {
		target = "./" + a.Target
	}
	command := []string{"-c", projectGoScript, "switchboard", op, target}
	args := []string{"create", "--pull=never", "--rm", "--interactive",
		"--network=none", "--read-only", "--user=65534:65534", "--cap-drop=ALL",
		"--security-opt=no-new-privileges", "--ipc=private", "--cgroupns=private",
		"--memory=768m", "--pids-limit=128", "--cpus=2", "--no-healthcheck",
		"--log-driver=none", "--tmpfs=/tmp:rw,exec,nosuid,nodev,mode=1777,size=512m",
		"--workdir=/", "--entrypoint=/bin/sh"}
	for _, env := range projectGoEnv {
		args = append(args, "--env", env)
	}
	args = append(args, image)
	out, err = c.command(ctx, append(args, command...)...).Output()
	c.id = strings.TrimSpace(string(out))
	if err != nil || !dockerID.MatchString(c.id) {
		return projectContainer{}, errors.New(isolationErr)
	}
	out, err = c.command(ctx, "container", "inspect", c.id).Output()
	if err != nil || !verifiedProjectContainer(out, c.id, image, command) {
		c.remove()
		return projectContainer{}, errors.New(isolationErr)
	}
	return c, nil
}

func (c projectContainer) remove() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.command(ctx, "rm", "-fv", c.id).Run()
}

func verifiedProjectContainer(data []byte, id, image string, command []string) bool {
	var result []struct {
		ID, Image string
		Mounts    []struct{}
		State     struct{ Status string }
		Config    struct {
			User, WorkingDir string
			Env, Cmd         []string
			Entrypoint       []string
			OpenStdin, Tty   bool
		}
		HostConfig struct {
			NetworkMode, PidMode, IpcMode, UTSMode, CgroupnsMode    string
			ReadonlyRootfs, Privileged, PublishAllPorts, AutoRemove bool
			Binds, CapDrop, CapAdd, SecurityOpt                     []string
			PortBindings, Tmpfs                                     map[string]json.RawMessage
			Devices, DeviceRequests, Mounts                         []json.RawMessage
			Memory, PidsLimit                                       int
			LogConfig                                               struct{ Type string }
		}
	}
	if json.Unmarshal(data, &result) != nil || len(result) != 1 {
		return false
	}
	c := result[0]
	h, cfg := c.HostConfig, c.Config
	return c.ID == id && c.Image == image && c.State.Status == "created" && len(c.Mounts) == 0 &&
		cfg.User == "65534:65534" && cfg.WorkingDir == "/" && cfg.OpenStdin && !cfg.Tty &&
		slices.Equal(cfg.Cmd, command) && slices.Equal(cfg.Entrypoint, []string{"/bin/sh"}) &&
		slices.Equal(slices.Sorted(slices.Values(cfg.Env)), slices.Sorted(slices.Values(projectGoEnv))) &&
		h.NetworkMode == "none" && h.PidMode == "" && h.IpcMode == "private" && h.UTSMode == "" &&
		h.CgroupnsMode == "private" && h.ReadonlyRootfs && !h.Privileged && !h.PublishAllPorts && h.AutoRemove &&
		len(h.Binds) == 0 && len(h.Mounts) == 0 && len(h.CapAdd) == 0 && len(h.PortBindings) == 0 &&
		len(h.Devices) == 0 && len(h.DeviceRequests) == 0 && slices.Equal(h.CapDrop, []string{"ALL"}) &&
		slices.Equal(h.SecurityOpt, []string{"no-new-privileges"}) &&
		h.Memory == 768<<20 && h.PidsLimit == 128 && h.LogConfig.Type == "none" &&
		len(h.Tmpfs) == 1 && string(h.Tmpfs["/tmp"]) == `"rw,exec,nosuid,nodev,mode=1777,size=512m"`
}
