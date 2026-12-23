package plain

import (
	"context"
	"fmt"

	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/frontend/rpc"
	"github.com/fclaude/nodwyn/internal/log"
)

// call is one operation on the task, on the daemon's connection.
func (c *Chat) call(method string, params map[string]any, result any) error {
	params["id"] = c.ID
	return c.Client.Call(c.ctx, method, params, result)
}

func (c *Chat) answer(prompt, reply string) error {
	return c.call("session.answer", map[string]any{"prompt_id": prompt, "reply": reply}, nil)
}

// abort stops the turn, also once the front-end's context has ended: that
// is when a turn most needs stopping.
func (c *Chat) abort() {
	_ = c.Client.Call(context.WithoutCancel(c.ctx), "session.abort", map[string]any{"id": c.ID}, nil)
}

func (c *Chat) info() (rpc.SessionDetails, error) {
	var info rpc.SessionDetails
	err := c.call("session.info", map[string]any{}, &info)
	return info, err
}

// subscribe follows the task's events and reads its history up to them,
// page by page, with the prompts waiting for an answer.
func (c *Chat) subscribe() (history []log.Event, pending []rpc.ClientEvent, err error) {
	var sub struct {
		Page    core.LogPage      `json:"page"`
		Pending []rpc.ClientEvent `json:"pending"`
	}
	if err := c.call("session.subscribe", map[string]any{"limit": 1000}, &sub); err != nil {
		return nil, nil, err
	}
	history, err = c.pages(sub.Page)
	return history, sub.Pending, err
}

// history is the task's whole log as it stands, so a resumed task shows the events of the runs before this one too.
func (c *Chat) history() ([]log.Event, error) {
	var first core.LogPage
	if err := c.call("log.read", map[string]any{"limit": 1000}, &first); err != nil {
		return nil, err
	}
	return c.pages(first)
}

// pages reads the pages after first up to the record first was read
// through. Each is decoded into a page of its own: decoding into the last
// one would reuse the array the history holds.
func (c *Chat) pages(first core.LogPage) ([]log.Event, error) {
	if first.Truncated {
		return nil, fmt.Errorf("the task's log has an incomplete tail; try again when its writer has finished")
	}
	events := first.Events
	for page := first; page.More; {
		var next core.LogPage
		if err := c.call("log.read", map[string]any{"after": page.Next, "through": first.Through, "limit": 1000}, &next); err != nil {
			return nil, err
		}
		if next.Next <= page.Next && next.More {
			return nil, fmt.Errorf("the task's log did not advance")
		}
		events = append(events, next.Events...)
		page = next
	}
	return events, nil
}

// relay keeps the task's events for follow and drainIdle as they come,
// any number of them while line mode waits for a line: the connection's own
// queue is bounded and closes when full, and a turn another client or the
// scheduler started goes on streaming while nobody here reads. arrived has
// a value after each, and after the connection ends, which lost says why.
func (c *Chat) relay() {
	c.arrived = make(chan struct{}, 1)
	go func() {
		for {
			ev, err := c.Client.Next(c.ctx)
			c.mu.Lock()
			if err != nil {
				c.lost = err
			} else {
				c.queue = append(c.queue, ev)
			}
			c.mu.Unlock()
			select {
			case c.arrived <- struct{}{}:
			default:
			}
			if err != nil {
				return
			}
		}
	}()
}

// take is the oldest event that has come, if one has (ok); gone says that
// none ever will, since the connection ended.
func (c *Chat) take() (ev rpc.ClientEvent, ok, gone bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) > 0 {
		ev = c.queue[0]
		c.queue = c.queue[1:]
		return ev, true, false
	}
	return ev, false, c.lost != nil
}

// lostWhy is why the connection ended.
func (c *Chat) lostWhy() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lost
}
