package server

import (
	"regexp"
	"strings"
	"time"
)

// Match the entire turn so a polite preface can't hide a real request.
var channelEnglishAcknowledgment = regexp.MustCompile(`^(?:(?:ok|okay)(?: |$))?(?:(?:fine|great|perfect|all right|alright|got it|understood|sounds good|thats (?:fine|okay|ok|great|perfect))(?: |$))?(thanks(?: a lot| very much)?|thank you(?: so much| very much)?)?$`)
var channelPortugueseAcknowledgment = regexp.MustCompile(`^(?:(?:ok|okay) )?(?:(?:ta|ta bom|ta bem|beleza|certo|tudo bem|tudo certo|entendi|otimo|perfeito|combinado)(?: |$))?((?:muito )?obrigad[oa]|valeu(?: mesmo)?)?$`)

func channelAcknowledgment(text string) (line string, gratitude bool) {
	words := strings.Join(foldWords(text), " ")
	switch words {
	case "":
		return "", false
	case "no thanks", "no thank you", "no thats fine", "no thats fine thank you":
		return "Okay.", true
	case "nao obrigado", "nao obrigada", "nao tudo bem":
		return "Tudo bem.", true
	}
	if parts := channelEnglishAcknowledgment.FindStringSubmatch(words); parts != nil {
		if parts[1] != "" {
			return "You're welcome.", true
		}
		return "Okay.", false
	}
	if parts := channelPortugueseAcknowledgment.FindStringSubmatch(words); parts != nil {
		if parts[1] != "" {
			return "De nada.", true
		}
		return "Tudo bem.", false
	}
	return "", false
}

// Questions are capabilities for a single read-only follow-up. No free-form
// question, worker prompt, or approval can be answered by an ambient "yes".
type ChannelQuestion struct {
	Kind       string    `json:"kind"`
	Session    string    `json:"session"`
	WorkerTask string    `json:"worker_task"`
	Expires    time.Time `json:"expires"`
	ConsumedBy string    `json:"consumed_by,omitempty"`
}

func isChannelResponse(text string) bool {
	words := foldWords(text)
	switch strings.Join(words, " ") {
	case "go ahead", "go for it", "go on", "do it", "do both", "please do", "please proceed", "sounds good", "looks good", "lets do it", "thats right", "sure thing", "you can", "all right", "of course", "pode fazer", "pode ir", "pode seguir", "vai em frente", "pode sim", "por favor", "isso mesmo", "pode continuar", "tudo bem", "manda ver":
		return true
	}
	for len(words) > 0 {
		switch words[0] {
		case "yes", "yeah", "yep", "yup", "ok", "okay", "please", "sure", "fine", "great", "good", "sounds", "right", "correct", "go", "ahead", "do", "it", "both", "proceed", "continue", "allow", "approve", "approved", "confirm", "confirmed", "no", "nope", "deny", "cancel", "stop", "thanks", "sim", "nao", "claro", "pode", "isso", "certo", "beleza", "obrigado", "obrigada", "aprovo", "permitir", "confirmo", "vai", "por", "favor", "faca", "segue", "continuei":
			words = words[1:]
		default:
			return false
		}
	}
	return true
}

func (s *Server) assistantReplyLocked(t *Task, line string) {
	s.finishChannelReplyLocked(t, line)
}

func (s *Server) resolveChannelResponseLocked(t *Task) bool {
	ack, gratitude := channelAcknowledgment(t.Text)
	if raw, rawGratitude := channelAcknowledgment(t.Raw); raw != "" {
		ack, gratitude = raw, rawGratitude
	}
	response := isChannelResponse(t.Text) || t.Raw != "" && isChannelResponse(t.Raw)
	if !response && ack == "" {
		return false
	}
	if gratitude || !response {
		s.assistantReplyLocked(t, ack)
		return true
	}
	line := "Please name the action and its target. I haven't sent anything to the worker."
	var previous *Task
	for i := len(s.reg.Tasks) - 1; i >= 0; i-- {
		p := s.reg.Tasks[i]
		if p == t || p.Channel != t.Channel || p.Plan != t.Plan || p.Created.After(t.Created) {
			continue
		}
		previous = p
		break
	}
	if previous != nil && previous.Question != nil && previous.Question.ConsumedBy == "" && previous.OwnerDevice == t.OwnerDevice {
		q := *previous.Question
		q.ConsumedBy = t.ID
		previous.Question = &q
		t.AnswerTo = previous.ID
		sess := s.channelSessionLocked(t.Channel)
		active := s.channelRunningLocked(t.Channel)
		switch strings.Join(foldWords(t.Text), " ") {
		case "no", "nope", "nao", "deny", "cancel":
			line = "Okay, I won't check."
		case "yes", "yes please", "please", "sure", "sim", "sim por favor", "por favor", "pode", "claro", "yeah", "yep", "ok", "okay":
			if q.Kind == "worker_status" && s.now().Before(q.Expires) && sess != nil && sess.ID == q.Session && active != nil && active.ID == q.WorkerTask {
				line = s.workerSummaryLocked(t.Channel, t.Plan)
			} else {
				line = "The worker or question changed. Please ask for the current status."
			}
		}
	} else if previous != nil && previous.Delegation != nil && previous.Delegation.State == "awaiting_approval" {
		line = "Review the assignment on screen. A spoken or typed confirmation can't approve it."
	} else if ack != "" {
		line = ack
	}
	s.assistantReplyLocked(t, line)
	return true
}

func (s *Server) workerSummaryLocked(channel, plan string) string {
	if line := s.watchdogChannelStatusLocked(channel, plan); line != "" {
		return line
	}
	if sess := s.channelSessionLocked(channel); sess != nil {
		line := sess.Agent + " is " + sess.Status + "."
		if active := s.channelRunningLocked(channel); sess.Status == SessBusy && active != nil && active.Plan == plan {
			line += " " + clip(s.activity[sess.ID], 200)
		}
		return strings.TrimSpace(line)
	}
	return "There is no live worker session."
}
