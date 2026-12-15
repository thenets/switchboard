package speechproc

import (
	"os"
	"os/exec"
	"sync"
)

type Worker struct {
	Process *os.Process
	In, Out *os.File
	Done    chan struct{}
	once    sync.Once
}

func Start(command string) (*Worker, error) {
	// Own the pipe ends so Wait can reap an idle exit without discarding
	// any bytes still buffered for a request reading stdout.
	stdin, In, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer stdin.Close()
	Out, stdout, err := os.Pipe()
	if err != nil {
		_ = In.Close()
		return nil, err
	}
	defer stdout.Close()
	cmd := exec.Command(command)
	cmd.Stdin, cmd.Stdout = stdin, stdout
	if err := cmd.Start(); err != nil {
		_ = In.Close()
		_ = Out.Close()
		return nil, err
	}
	p := &Worker{Process: cmd.Process, In: In, Out: Out, Done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.Done)
	}()
	return p, nil
}

func (p *Worker) Stop() {
	p.once.Do(func() {
		_ = p.Process.Kill()
		_ = p.In.Close()
		_ = p.Out.Close()
		<-p.Done
	})
}
