package main

import (
	"testing"

	"switchboard/internal/client"
)

func TestChatHelp(t *testing.T) {
	previous := apiClient
	apiClient = &client.Client{}
	defer func() { apiClient = previous }()
	for _, flag := range []string{"--help", "-h"} {
		if err := cmdChat([]string{flag}); err != nil {
			t.Fatal(err)
		}
	}
}
