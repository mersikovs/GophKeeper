package ui

import (
	"context"
	"sync"

	tea "charm.land/bubbletea/v2"
)

type ops struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newOps() *ops {
	ctx, cancel := context.WithCancel(context.Background())
	return &ops{ctx: ctx, cancel: cancel}
}

func (o *ops) track(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	o.wg.Add(1)
	return func() tea.Msg {
		defer o.wg.Done()
		return cmd()
	}
}

func (o *ops) shutdown() {
	if o == nil {
		return
	}
	o.cancel()
	o.wg.Wait()
}

func (m model) cmdCtx() context.Context {
	if m.ops != nil {
		return m.ops.ctx
	}
	return context.Background()
}

func (m model) track(cmd tea.Cmd) tea.Cmd {
	if m.ops == nil {
		return cmd
	}
	return m.ops.track(cmd)
}

func (m model) cancelOps() {
	if m.ops != nil {
		m.ops.cancel()
	}
}
