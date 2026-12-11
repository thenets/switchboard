.PHONY: build test

build:
	go build -o bin/switchboard ./cmd/switchboard

test:
	go vet ./...
	go test ./...
