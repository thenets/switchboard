package machines

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Suggestion is a Host entry of the server's SSH config, offered as a
// ready-to-add machine (§2.1). Reading the config is for suggestions
// only: connections never use it.
type Suggestion struct {
	Name         string `json:"name"`
	Host         string `json:"host"`
	User         string `json:"user"`
	Port         int    `json:"port"`
	IdentityFile string `json:"identity_file,omitempty"` // only when the config names one
}

// Suggest reads config (the server user's ~/.ssh/config) and asks
// `ssh -G` for each real host's settings; wildcards are skipped. No
// config: no suggestions.
func Suggest(config, home string) []Suggestion {
	f, err := os.Open(config)
	if err != nil {
		return []Suggestion{}
	}
	defer f.Close()
	type block struct {
		hosts []string
		ident bool
	}
	var blocks []*block
	var cur *block
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, _ := strings.Cut(strings.ReplaceAll(line, "=", " "), " ")
		switch strings.ToLower(key) {
		case "host":
			cur = &block{}
			blocks = append(blocks, cur)
			for _, h := range strings.Fields(val) {
				if !strings.ContainsAny(h, "*?!") {
					cur.hosts = append(cur.hosts, h)
				}
			}
		case "match":
			cur = nil
		case "identityfile":
			if cur != nil {
				cur.ident = true
			}
		}
	}
	out := []Suggestion{}
	seen := map[string]bool{}
	for _, b := range blocks {
		for _, h := range b.hosts {
			if seen[h] {
				continue
			}
			seen[h] = true
			s, ok := sshG(config, h, home)
			if !ok {
				continue
			}
			if !b.ident {
				s.IdentityFile = ""
			}
			out = append(out, s)
		}
	}
	return out
}

func sshG(config, host, home string) (Suggestion, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ssh", "-G", "-F", config, "--", host).Output()
	if err != nil {
		return Suggestion{}, false
	}
	s := Suggestion{Name: suggestName(host), Port: 22}
	for _, l := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(l, " ")
		switch k {
		case "hostname":
			s.Host = v
		case "user":
			s.User = v
		case "port":
			s.Port, _ = strconv.Atoi(v)
		case "identityfile":
			if s.IdentityFile == "" {
				if strings.HasPrefix(v, "~/") {
					v = filepath.Join(home, v[2:])
				}
				s.IdentityFile = v
			}
		}
	}
	return s, s.Host != ""
}

func suggestName(host string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(host) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0:
			b.WriteRune('-')
		}
	}
	n := strings.Trim(b.String(), "-")
	if len(n) > 32 {
		n = n[:32]
	}
	return n
}
