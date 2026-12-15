// Package asr runs a single offline speech recognizer on the paired host.
package asr

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"switchboard/internal/speechproc"
	"switchboard/internal/vocab"
)

type request struct {
	Locale string   `json:"locale"`
	PCM    []byte   `json:"pcm"` // mono 16 kHz signed little-endian 16-bit
	Hints  []string `json:"hints"`
}
type result struct {
	Text string `json:"text"`
}

type Service struct {
	command string
	ctx     context.Context
	cancel  context.CancelFunc
	busy    chan struct{} // exclusive access to worker, including Close
	worker  *speechproc.Worker
}

func New(command string) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{command: command, ctx: ctx, cancel: cancel, busy: make(chan struct{}, 1)}
}
func (s *Service) Close() {
	s.cancel()
	s.busy <- struct{}{}
	defer func() { <-s.busy }()
	if s.worker != nil {
		s.worker.Stop()
		s.worker = nil
	}
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.ServeWithNames(w, r, vocab.Names{})
}

func (s *Service) ServeWithNames(w http.ResponseWriter, r *http.Request, names vocab.Names) {
	if !filepath.IsAbs(s.command) || s.ctx.Err() != nil {
		http.Error(w, "recognition unavailable", 503)
		return
	}
	var req request
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 3<<20))
	if d.Decode(&req) != nil || d.Decode(new(json.RawMessage)) != io.EOF ||
		(req.Locale != "en-US" && req.Locale != "pt-BR") || req.PCM == nil || len(req.PCM)%2 != 0 || len(req.PCM) > 60*32000 || len(req.Hints) > 100 {
		http.Error(w, "invalid speech request", 400)
		return
	}
	for _, hint := range req.Hints {
		if len(hint) > 256 {
			http.Error(w, "invalid hint", 400)
			return
		}
	}
	select {
	case s.busy <- struct{}{}:
	default:
		http.Error(w, "recognizer busy", 503)
		return
	}
	// An empty clip loads the model while the phone is still listening.
	if len(req.PCM) == 0 {
		go func() { defer func() { <-s.busy }(); s.exchange(s.ctx, req) }()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"text":""}`)
		return
	}
	defer func() { <-s.busy }()
	req.Hints = names.Hints(req.Hints)
	out, ok := s.exchange(r.Context(), req)
	if !ok {
		http.Error(w, "recognition failed", 502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	out.Text = names.Resolve(out.Text)
	json.NewEncoder(w).Encode(out)
}

func (s *Service) exchange(parent context.Context, req request) (result, bool) {
	timeout := 15 * time.Second
	if len(req.PCM) == 0 {
		// First-run Metal compilation can take tens of seconds during asynchronous warm-up.
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if s.ctx.Err() != nil || ctx.Err() != nil {
		return result{}, false
	}
	if s.worker != nil {
		select {
		case <-s.worker.Done:
			s.worker.Stop()
			s.worker = nil
		default:
		}
	}
	if s.worker == nil {
		p, err := speechproc.Start(s.command)
		if err != nil {
			return result{}, false
		}
		s.worker = p
	}
	p := s.worker
	stop := context.AfterFunc(ctx, p.Stop)
	shutdown := context.AfterFunc(s.ctx, p.Stop)
	var out result
	err := json.NewEncoder(p.In).Encode(req)
	if err == nil {
		var line []byte
		line, err = bufio.NewReaderSize(p.Out, 16384).ReadSlice('\n')
		if err == nil {
			err = json.Unmarshal(line, &out)
		}
	}
	stopped, closed := stop(), shutdown()
	if err != nil || !stopped || !closed || ctx.Err() != nil || s.ctx.Err() != nil {
		p.Stop()
		s.worker = nil
		return result{}, false
	}
	out.Text = strings.TrimSpace(out.Text)
	return out, true
}
