// Package tts streams PCM from a host speech synthesis worker.
package tts

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

const (
	maxBody        = 256 << 10
	maxFrame       = 32768
	requestTime    = 2 * time.Minute
	frameWriteTime = 5 * time.Second
)

type request struct {
	Text   string `json:"text"`
	Locale string `json:"locale"`
}

// Service owns one persistent worker and serializes exchanges on its pipes.
type Service struct {
	command string
	ctx     context.Context
	cancel  context.CancelFunc
	slots   chan struct{} // one active exchange and at most one waiting request
	flight  chan struct{} // exclusive use of the worker protocol

	mu     sync.Mutex // serializes worker replacement with Close
	worker *worker
}

// New creates a lazy service. The command is an absolute executable path.
// An empty command disables synthesis.
func New(command string) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{command: command, ctx: ctx, cancel: cancel,
		slots: make(chan struct{}, 2), flight: make(chan struct{}, 1)}
}

// Close stops worker I/O and reaps the process. It is safe to call repeatedly.
func (s *Service) Close() {
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.worker != nil {
		s.worker.Stop()
		s.worker = nil
	}
}

// ServeHTTP accepts POST requests and streams 24 kHz mono signed 16-bit
// little-endian PCM. Each frame has a 4-byte big-endian length, with zero
// marking success. EOF without that marker indicates failure.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !filepath.IsAbs(s.command) || s.ctx.Err() != nil {
		http.Error(w, "speech synthesis unavailable", http.StatusServiceUnavailable)
		return
	}
	req, ok := readRequest(w, r)
	if !ok {
		return
	}
	if req.Text == "" {
		done := s.prewarm(req)
		// Legacy callers expect an immediate acknowledgment. A phone starting
		// a call can wait off the audio path for actual model readiness.
		if r.Header.Get("X-Switchboard-Warmup") == "wait" {
			if done == nil {
				http.Error(w, "speech synthesis busy", http.StatusTooManyRequests)
				return
			}
			select {
			case err := <-done:
				if err != nil {
					http.Error(w, "speech synthesis warm-up failed", http.StatusBadGateway)
					return
				}
				w.Header().Set("X-Switchboard-Warmup", "ready")
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		http.Error(w, "speech synthesis busy", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTime)
	defer cancel()
	select {
	case s.flight <- struct{}{}:
		defer func() { <-s.flight }()
	case <-s.ctx.Done():
		http.Error(w, "speech synthesis unavailable", http.StatusServiceUnavailable)
		return
	case <-ctx.Done():
		if r.Context().Err() == nil {
			http.Error(w, "speech synthesis timed out", http.StatusGatewayTimeout)
		}
		return
	}

	started := false
	rc := http.NewResponseController(w)
	defer func() {
		if started {
			_ = rc.SetWriteDeadline(time.Time{})
		}
	}()
	send := func(frame []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.ctx.Err(); err != nil {
			return err
		}
		if !started {
			w.Header().Set("Content-Type", "application/octet-stream")
			started = true
		}
		deadline := time.Now().Add(frameWriteTime)
		if end, _ := ctx.Deadline(); end.Before(deadline) {
			deadline = end
		}
		_ = rc.SetWriteDeadline(deadline)
		if _, err := w.Write(frame); err != nil {
			return err
		}
		if err := rc.Flush(); !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		return nil
	}

	req.Text = Prepare(req.Text, req.Locale)
	var err error
	if req.Text == "" {
		err = send(make([]byte, 4))
	} else {
		err = s.exchange(ctx, req, send)
	}
	if err != nil && !started && r.Context().Err() == nil {
		switch {
		case s.ctx.Err() != nil:
			http.Error(w, "speech synthesis unavailable", http.StatusServiceUnavailable)
		case ctx.Err() != nil:
			http.Error(w, "speech synthesis timed out", http.StatusGatewayTimeout)
		default:
			http.Error(w, "speech synthesis worker failed", http.StatusBadGateway)
		}
	}
}

func readRequest(w http.ResponseWriter, r *http.Request) (request, bool) {
	var in struct {
		Text   *string `json:"text"`
		Locale string  `json:"locale"`
	}
	body := r.Body
	if body == nil {
		body = http.NoBody
	}
	d := json.NewDecoder(http.MaxBytesReader(w, body, maxBody))
	err := d.Decode(&in)
	if err == nil {
		err = d.Decode(new(json.RawMessage))
		if err == io.EOF && in.Text != nil && (in.Locale == "en-US" || in.Locale == "pt-BR") {
			return request{Text: *in.Text, Locale: in.Locale}, true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
	} else {
		http.Error(w, "expected text and an en-US or pt-BR locale", http.StatusBadRequest)
	}
	return request{}, false
}

// Warm-up never queues ahead of a reply. The worker finishes even if the
// caller disconnects, so cancelling a call doesn't discard a loading model.
func (s *Service) prewarm(req request) <-chan error {
	select {
	case s.slots <- struct{}{}:
	default:
		return nil
	}
	select {
	case s.flight <- struct{}{}:
		done := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(s.ctx, requestTime)
			defer cancel()
			err := s.exchange(ctx, req, nil)
			<-s.flight
			<-s.slots
			done <- err
		}()
		return done
	default:
		<-s.slots
		return nil
	}
}

// A nil send denotes prewarm, whose response must contain only the end marker.
func (s *Service) exchange(ctx context.Context, req request, send func([]byte) error) error {
	p, err := s.getWorker(ctx)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, p.Stop)
	defer stop()
	if err := streamFrames(p, req, send); err != nil {
		p.Stop()
		return err
	}
	if !stop() || ctx.Err() != nil || s.ctx.Err() != nil {
		p.Stop()
		return context.Canceled
	}
	return nil
}

func streamFrames(p *worker, req request, send func([]byte) error) error {
	if err := json.NewEncoder(p.In).Encode(req); err != nil {
		return err
	}
	frame := make([]byte, 4+maxFrame)
	for {
		if _, err := io.ReadFull(p.Out, frame[:4]); err != nil {
			return err
		}
		n := binary.BigEndian.Uint32(frame[:4])
		if n > maxFrame || n%2 != 0 || (send == nil && n != 0) {
			return errors.New("invalid speech synthesis worker frame")
		}
		if send != nil {
			if _, err := io.ReadFull(p.Out, frame[4:4+n]); err != nil {
				return err
			}
			if err := send(frame[:4+n]); err != nil {
				return err
			}
		}
		if n == 0 {
			return nil
		}
	}
}
