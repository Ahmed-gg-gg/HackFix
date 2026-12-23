package main

import (
	"context"
	"errors"
	"sync"
)

// Job is one long task running in the background. The page polls it, so it
// has its own lock and never waits for the App's.
type Job struct {
	mu     sync.Mutex
	view   JobView
	cancel context.CancelFunc
}

type JobView struct {
	Kind    string `json:"kind"`
	Step    T      `json:"step"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Phase   int    `json:"phase,omitempty"` // of Phases, in a job made of several
	Phases  int    `json:"phases,omitempty"`
	Running bool   `json:"running"`
	Error   *T     `json:"error,omitempty"`
	Result  any    `json:"result,omitempty"`
}

func (j *Job) View() JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.view
}

func (j *Job) step(t T, done, total int64) {
	j.mu.Lock()
	j.view.Step, j.view.Done, j.view.Total = t, done, total
	j.mu.Unlock()
}

func (j *Job) phase(n, of int) {
	j.mu.Lock()
	j.view.Phase, j.view.Phases = n, of
	j.mu.Unlock()
}

// start runs fn unless another job is still going.
func (j *Job) start(kind string, fn func(context.Context) (any, error)) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.view.Running {
		return tErr{"فيه عملية شغالة، استناها تخلص أو الغيها", "Another task is running; wait for it or cancel it"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.view, j.cancel = JobView{Kind: kind, Running: true}, cancel
	go func() {
		r, err := fn(ctx)
		cancel()
		j.mu.Lock()
		defer j.mu.Unlock()
		j.view.Running, j.view.Result = false, r
		if err != nil {
			e := T{err.Error(), err.Error()}
			var t tErr
			if errors.As(err, &t) {
				e = T(t)
			} else if errors.Is(err, context.Canceled) || errors.Is(err, errCancelled) {
				e = T{"اتلغت", "Cancelled"}
			}
			j.view.Error, j.view.Result = &e, nil
		}
	}()
	return nil
}

func (j *Job) stop() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancel != nil {
		j.cancel()
	}
}
