package collector

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type Runner interface {
	Name() string
	Run(ctx context.Context)
	RunOnce(ctx context.Context) error
}

type Group struct {
	runners []Runner
}

func NewGroup(runners ...Runner) *Group {
	return &Group{runners: runners}
}

func (g *Group) Names() []string {
	names := make([]string, len(g.runners))
	for i, runner := range g.runners {
		names[i] = runner.Name()
	}
	return names
}

func (g *Group) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for _, runner := range g.runners {
		workers.Add(1)
		go func(runner Runner) {
			defer workers.Done()
			runner.Run(ctx)
		}(runner)
	}
	workers.Wait()
}

func (g *Group) RunOnce(ctx context.Context) error {
	if len(g.runners) == 0 {
		return nil
	}

	var workers sync.WaitGroup
	errs := make(chan error, len(g.runners))
	for _, runner := range g.runners {
		workers.Add(1)
		go func(runner Runner) {
			defer workers.Done()
			if err := runner.RunOnce(ctx); err != nil {
				errs <- fmt.Errorf("%s: %w", runner.Name(), err)
			}
		}(runner)
	}
	workers.Wait()
	close(errs)

	var joined []error
	for err := range errs {
		joined = append(joined, err)
	}
	return errors.Join(joined...)
}
