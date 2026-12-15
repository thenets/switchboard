package server

import (
	"encoding/json"
	"regexp"
	"strings"
)

var detailedChannelSpeech = regexp.MustCompile(`\b(?:in detail|all (?:the )?details|more details|full (?:explanation|details|report)|detailed (?:explanation|answer|report)|read (?:it all|everything|the (?:whole|full) (?:answer|report))|walk me through|em detalhes|com detalhes|mais detalhes|todos os detalhes|detalhadamente|relatorio completo|leia tudo)\b`)

func wantsDetailedChannelSpeech(text string) bool {
	return detailedChannelSpeech.MatchString(strings.Join(foldWords(text), " "))
}

// Accept older voice envelopes, but never use an independently authored
// spoken answer. New replies are a single plain-text message.
func channelAssistantReply(answer string, voice bool) string {
	if !voice {
		return answer
	}
	candidate := strings.TrimSpace(answer)
	if first, body, ok := strings.Cut(candidate, "\n"); ok && (strings.EqualFold(first, "```json") || first == "```") {
		candidate = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), "```"))
	}
	var reply struct{ Text string }
	if json.Unmarshal([]byte(candidate), &reply) == nil && strings.TrimSpace(reply.Text) != "" {
		return reply.Text
	}
	if strings.HasPrefix(candidate, `{"text":`) && !json.Valid([]byte(candidate)) {
		return "I couldn't read the response. Please try again."
	}
	return answer
}

var channelMarkdownLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^\s)]*(?:\([^)]*\)[^\s)]*)*\)`)
var channelMarkdownPrefix = regexp.MustCompile(`^(?:#{1,6} |>(?: |$)|[-+*] |[0-9]+[.)] )+`)
var channelMarkdownEmphasis = regexp.MustCompile(`(^|[^\pL\pN_])_([^_]+)_`)
var channelMarkdownBold = regexp.MustCompile(`(\*\*|__|~~)(.+?)(\*\*|__|~~)`)

var channelList = regexp.MustCompile(`^([-+*•]|[0-9]+[.)])\s+`)
var channelHeading = regexp.MustCompile(`^#{1,6}\s+`)
var channelTableRule = regexp.MustCompile(`^\|?\s*:?[-]+:?\s*(\|\s*:?[-]+:?\s*)+\|?$`)

// Match ReplyCard's screen-only blocks. Keep prose after each block, even
// when the model returns a long answer or leaves the final fence open.
func plainChannelSpeech(text string) string {
	raw := strings.Split(text, "\n")
	var lines []string
	var fence string
	var table, list, log, logStarted bool
	for i, original := range raw {
		line := strings.TrimSpace(original)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
			table, list, log = false, false, false
			continue
		}
		if channelHeading.MatchString(line) {
			title := strings.ToLower(channelHeading.ReplaceAllString(line, ""))
			logStarted = false
			log = title == "build log" || title == "logs" || title == "log"
			table, list = false, false
			continue
		}
		if log {
			// A blank line after the log starts a new prose paragraph.
			if line != "" {
				logStarted = true
			} else if logStarted {
				log = false
			}
			continue
		}
		if strings.Contains(line, "|") && (table || i+1 < len(raw) && channelTableRule.MatchString(strings.TrimSpace(raw[i+1]))) {
			table, list = true, false
			continue
		}
		table = false
		list = channelList.MatchString(line) || list && (line == "" || strings.HasPrefix(original, "  ") || strings.HasPrefix(original, "\t"))
		if list || line == "" {
			continue
		}
		line = channelMarkdownPrefix.ReplaceAllString(line, "")
		line = channelMarkdownLink.ReplaceAllString(line, "$1")
		line = channelMarkdownEmphasis.ReplaceAllString(line, "$1$2")
		line = channelMarkdownBold.ReplaceAllString(line, "$2")
		lines = append(lines, strings.ReplaceAll(line, "`", ""))
	}
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

// The live event and a phone reconnecting via task history must agree.
func (t *Task) messageSpeech(text string) string {
	speech := plainChannelSpeech(text)
	// Empty spoken means "play the raw reply" to clients.
	if speech == "" && strings.TrimSpace(text) != "" {
		speech = "The details are in the chat."
	}
	t.Spoken = ""
	if speech != text {
		t.Spoken = speech
	}
	return speech
}

func (s *Server) finishChannelReplyLocked(t *Task, text string) {
	s.emit(Event{Type: "speak", Channel: t.Channel, Plan: t.Plan, Session: t.Session, Task: t.ID, Text: t.messageSpeech(text)})
	s.finishLocked(t, TaskDone, text, "")
}
