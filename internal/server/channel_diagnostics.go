package server

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// Match the entire owner request, never a model's proposed command or a
// substring of a larger operation. Punctuation that can join shell commands
// must survive normalization. The capture selects a fixed operation only.
var diagnosticRequest = regexp.MustCompile("^(?:(?:okay|ok|nice|now|please|can you|could you) )*" +
	`(?:(?:ask|tell) (?:the )?(?:harness|worker|codex|it) to |send to (?:the )?(?:harness|worker|codex) that you (?:want(?:ed)? ){1,2}to )?` +
	`(?:(?:run|execute|show) (?:the )?)?(pwd|df(?: -h)?)(?: command)?` +
	`(?: and (?:show me the output|see what will be returned)| i want to see (?:the amount of data available|how much space is available)(?: df)?)?(?: please)?$`)

func diagnosticName(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	text = strings.NewReplacer("`pwd`", "pwd", "`df`", "df", "`df -h`", "df -h", ", ", " ", ". ", " ").Replace(text)
	match := diagnosticRequest.FindStringSubmatch(strings.TrimRight(text, ".?!"))
	if match == nil {
		return ""
	}
	return match[1]
}

// A worker can write in its workspace. Never grant it a general turn for
// a read. Run the fixed binary in the verified worker directory instead.
// Enter and return with s.mu held, releasing it during the process wait.
func (s *Server) localDiagnosticLocked(t *Task, session string, generation uint64) bool {
	name := diagnosticName(t.Text)
	if name == "" || t.Raw != "" && diagnosticName(t.Raw) != name || t.Plan != "" || t.Fresh || t.Origin != OriginLuiz {
		return false
	}
	ch, err := s.findChannelLocked(t.Channel)
	sess := s.channelSessionLocked(t.Channel)
	if err != nil || ch.Archived || ch.Pending || ch.Machine != "" || ch.WorkGeneration != generation ||
		sess == nil || sess.ID != session || sess.Dir != ch.Dir || s.channelIsolationErrorLocked(sess) != nil {
		return false
	}
	dir := sess.Dir
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch name {
	case "pwd":
		cmd = exec.CommandContext(ctx, "/bin/pwd")
	case "df":
		cmd = exec.CommandContext(ctx, "/bin/df")
	case "df -h":
		cmd = exec.CommandContext(ctx, "/bin/df", "-h")
	default:
		return false
	}
	cmd.Dir, cmd.Env = dir, []string{"LC_ALL=C"}
	s.mu.Unlock()
	out, err := cmd.Output()
	s.mu.Lock()
	if !t.open() {
		return true
	}
	line := "I couldn't run the workspace check."
	if s.channelSessionLocked(t.Channel) != sess || ch.WorkGeneration != generation || sess.Dir != dir {
		line = "The worker changed during the check. Please ask again."
	} else if err == nil {
		line = "Here’s the workspace path."
		if name != "pwd" {
			line = "Here’s the disk usage."
		}
		line += "\n\n```text\n" + strings.TrimSuffix(string(out), "\n") + "\n```"
	}
	s.assistantReplyLocked(t, line)
	return true
}
