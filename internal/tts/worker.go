package tts

import (
	"context"
	"switchboard/internal/speechproc"
)

type worker = speechproc.Worker

func (s *Service) getWorker(ctx context.Context) (*worker, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p := s.worker; p != nil {
		select {
		case <-p.Done:
			p.Stop()
		default:
			return p, nil
		}
	}
	p, err := speechproc.Start(s.command)
	s.worker = p
	return p, err
}
