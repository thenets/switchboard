package server

import (
	"maps"
	"os"
	"strings"
	"sync"
	"testing"

	"switchboard/internal/auth"
)

func TestMCPRemoteChannelLaunchCredentials(t *testing.T) {
	const (
		workerURL      = "https://switchboard.example:8765"
		oldPin         = "old-test-pin"
		currentPin     = "current-test-pin"
		providerSecret = "test-provider-secret"
	)
	for _, test := range []struct {
		name, url, credential string
		channel               bool
		wantCredentials       bool
	}{
		{name: "enabled channel", url: workerURL, credential: "session", channel: true, wantCredentials: true},
		{name: "ordinary remote session", url: workerURL, credential: "session"},
		{name: "remote MCP disabled", credential: "session", channel: true},
		{name: "owner credential rejected", url: workerURL, credential: "owner", channel: true},
		{name: "another session credential rejected", url: workerURL, credential: "another session", channel: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := &mcpRemoteHost{fakeHost: newFakeHost(), starts: make(map[string]map[string]string)}
			hub := &mcpRemoteHub{fakeHub: &fakeHub{h: host.fakeHost, online: true}, host: host}
			s, store := newMCPHTTPServer(t, Config{
				MCP: true, MCPWorkerURL: test.url, Pin: oldPin, Machines: hub,
				RotateTLS: func() (string, error) { return currentPin, nil },
			})
			if _, err := s.RotateTLS(auth.Caller{Role: auth.Owner, Name: "test"}); err != nil {
				t.Fatal(err)
			}
			owner := issueMCPBearer(t, store, "owner", auth.Owner)
			s.cfg.AgentEnv = func(id string) map[string]string {
				token := store.AgentToken(id)
				switch test.credential {
				case "owner":
					token = owner
				case "another session":
					token = store.AgentToken("another-session")
				}
				return map[string]string{
					"SWITCHBOARD_TOKEN": token, "SWITCHBOARD_PIN": oldPin, "ANTHROPIC_API_KEY": providerSecret,
				}
			}

			const dir = "/home/dev/work/api"
			var session Session
			if test.channel {
				channel, err := s.CreateChannelOn("remote-fixture", dir, "", "fake", "lab", luiz)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.SendChannel(channel.ID, "fixture work", "", "", luiz); err != nil {
					t.Fatal(err)
				}
				tick(s)
				session = channelSession(t, s, channel.Name)
			} else {
				var err error
				session, err = s.StartSessionOn("fake", dir, "", "lab", luiz)
				if err != nil {
					t.Fatal(err)
				}
			}

			env, started := host.startEnv(session.Terminal)
			if !started {
				t.Fatal("session did not launch on the remote host")
			}
			want := map[string]string{}
			token := store.AgentToken(session.ID)
			if test.wantCredentials {
				want = map[string]string{
					"SWITCHBOARD_MCP_URL": workerURL, "SWITCHBOARD_MCP_PIN": currentPin, "SWITCHBOARD_MCP_TOKEN": token,
				}
			}
			if !maps.Equal(env, want) {
				t.Errorf("remote environment did not match the expected session scoping")
			}
			data, err := os.ReadFile(s.cfg.registryPath())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), token) || strings.Contains(string(data), owner) || strings.Contains(string(data), providerSecret) {
				t.Fatal("session credentials were persisted in the registry")
			}
		})
	}
}

type mcpRemoteHub struct {
	*fakeHub
	host *mcpRemoteHost
}

func (h *mcpRemoteHub) MachineHost(string) Host { return h.host }

type mcpRemoteHost struct {
	*fakeHost
	mu     sync.Mutex
	starts map[string]map[string]string
}

func (h *mcpRemoteHost) Start(name, dir string, env map[string]string, argv []string, log string) error {
	h.mu.Lock()
	h.starts[name] = maps.Clone(env)
	h.mu.Unlock()
	return h.fakeHost.Start(name, dir, env, argv, log)
}

func (h *mcpRemoteHost) startEnv(name string) (map[string]string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	env, found := h.starts[name]
	return maps.Clone(env), found
}
