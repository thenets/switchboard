package server

import "switchboard/internal/auth"

// This role is used only within the MCP broker. API authentication cannot
// populate the assistant scope, and API authorization rejects the role.
const mcpAssistant auth.Role = "mcp-assistant"

func assistantCaller(channel, plan string) auth.Caller {
	return auth.Caller{Role: mcpAssistant, AssistantChannel: channel, AssistantPlan: plan}
}

func assistantTurnCaller(channel, plan, task string) auth.Caller {
	c := assistantCaller(channel, plan)
	c.AssistantTask = task
	return c
}

// mcpCallerChannel resolves a channel-scoped caller's current access scope.
func (s *Server) mcpCallerChannel(c auth.Caller) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mcpCallerChannelLocked(c)
}

func (s *Server) mcpCallerChannelLocked(c auth.Caller) string {
	var channel string
	switch c.Role {
	case auth.Agent:
		sess, err := s.findLocked(c.Session)
		if err != nil || !sess.live() {
			return ""
		}
		channel = sess.Channel
	case mcpAssistant:
		channel = c.AssistantChannel
		if c.AssistantPlan != "" {
			plan, err := s.findPlanLocked(c.AssistantPlan)
			if err != nil || plan.Channel != channel {
				return ""
			}
		}
	}
	if channel == "" {
		return ""
	}
	ch, err := s.findChannelLocked(channel)
	if err != nil || ch.ID != channel || ch.Pending || ch.Archived {
		return ""
	}
	return channel
}

func (s *Server) mcpAssistantTurnOpenLocked(c auth.Caller) bool {
	t := s.taskLocked(c.AssistantTask)
	return t != nil && t.Assistant && t.Status == TaskRunning && t.Channel == c.AssistantChannel &&
		t.Plan == c.AssistantPlan && s.mcpCallerChannelLocked(c) != ""
}
