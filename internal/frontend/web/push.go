package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fclaude/nodwyn/internal/frontend/rpc"
	"github.com/fclaude/nodwyn/internal/push"
)

// subscription is a device's push subscription and what its person chose to
// be told: that a task needs an answer always, and that one finished when
// Finished is set.
type subscription struct {
	push.Subscription
	Finished bool `toml:"finished,omitempty" json:"finished"`
}

// pushKeyFile holds the key that signs what push services are sent. It is
// beside devices.toml and not in the keychain, since a locked keychain is
// one of the things worth telling: the directory is private to the person
// (0700, the file 0600) and closed to a task's file tools.
func (d *Devices) pushKeyFile() string { return filepath.Join(filepath.Dir(d.path), "push-key.pem") }

// errSame ends a change that would write the file as it is.
var errSame = errors.New("nothing changed")

// Subscribe has the device named name told through sub. A browser has one
// subscription, so a device paired with it earlier under another name loses
// it: the phone would be told twice.
func (d *Devices) Subscribe(name string, sub subscription) error {
	if err := sub.Check(); err != nil {
		return err
	}
	err := d.change(func(f *deviceFile) error {
		i := slices.IndexFunc(f.Device, func(x Device) bool { return x.Name == name })
		if i < 0 {
			return fmt.Errorf("no paired device is named %q", name)
		}
		if had := f.Device[i].Push; had != nil && *had == sub {
			return errSame
		}
		for j := range f.Device {
			if p := f.Device[j].Push; p != nil && p.Endpoint == sub.Endpoint {
				f.Device[j].Push = nil
			}
		}
		f.Device[i].Push = &sub
		return nil
	})
	if errors.Is(err, errSame) {
		return nil
	}
	return err
}

// Unsubscribe forgets the subscription of the device named name: the one at
// endpoint, or any when endpoint is "". One the browser has replaced
// meanwhile stays.
func (d *Devices) Unsubscribe(name, endpoint string) error {
	err := d.change(func(f *deviceFile) error {
		for i := range f.Device {
			x := &f.Device[i]
			if x.Name == name && x.Push != nil && (endpoint == "" || x.Push.Endpoint == endpoint) {
				x.Push = nil
				return nil
			}
		}
		return errSame
	})
	if errors.Is(err, errSame) {
		return nil
	}
	return err
}

// pushMethod answers a paired browser about its own notices: the key it
// subscribes with (push.key), the subscription it made (push.subscribe) and
// the end of it (push.unsubscribe).
func (b *bridge) pushMethod(req request, device Device) (json.RawMessage, error) {
	decode := func(v any) error {
		if len(req.Params) == 0 {
			return nil
		}
		decoder := json.NewDecoder(strings.NewReader(string(req.Params)))
		decoder.DisallowUnknownFields()
		if decoder.Decode(v) != nil {
			return errors.New("invalid parameters")
		}
		return nil
	}
	switch req.Method {
	case "push.key":
		if err := decode(&struct{}{}); err != nil {
			return nil, err
		}
		key, err := push.EnsureKey(b.devices.pushKeyFile())
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{"key": key.Public()})
	case "push.subscribe":
		var sub subscription
		if err := decode(&sub); err != nil {
			return nil, err
		}
		return marshal(struct{}{}, b.devices.Subscribe(device.Name, sub))
	case "push.unsubscribe":
		if err := decode(&struct{}{}); err != nil {
			return nil, err
		}
		return marshal(struct{}{}, b.devices.Unsubscribe(device.Name, ""))
	}
	return nil, errors.New("unknown method")
}

// Pusher tells paired browsers what the daemon noticed while nobody looked
// (rpc.WithPush). The daemon sends, and not the console's bridge, since it
// alone knows every window there is and runs when no console does.
type Pusher struct {
	Devices *Devices
	Sender  push.Sender
	Log     io.Writer // is told of a notice that could not be sent
}

// Tell sends notice to every device that asked for its kind and has no
// window open. The list is read each time, so that a device revoked a moment
// ago is told nothing.
func (p Pusher) Tell(ctx context.Context, notice rpc.PushNotice) {
	devices, err := p.Devices.List()
	if err != nil {
		p.logf("the devices could not be read: %v", err)
		return
	}
	devices = slices.DeleteFunc(devices, func(d Device) bool {
		return d.Push == nil || notice.Open[d.Name] || notice.Kind == rpc.PushFinished && !d.Push.Finished ||
			// Signed out: its cookie opens nothing, though the file still
			// names it until it is next used (Check).
			time.Since(d.LastSeen) > idleLife
	})
	if len(devices) == 0 {
		return
	}
	key, err := push.LoadKey(p.Devices.pushKeyFile())
	if err != nil {
		p.logf("the key could not be read: %v", err)
		return
	}
	// The kind picks the words in the browser (sw.js), and the id the task a
	// tap opens. Both are read by the browser alone.
	message, err := json.Marshal(struct {
		Kind string `json:"kind"`
		ID   string `json:"id,omitempty"`
	}{notice.Kind, notice.ID})
	if err != nil {
		return
	}
	var sending sync.WaitGroup
	for _, d := range devices {
		sending.Go(func() {
			err := p.Sender.Send(ctx, key, d.Push.Subscription, message)
			if errors.Is(err, push.ErrGone) {
				p.logf("%s takes no more notices: its browser ended them", d.Name)
				err = p.Devices.Unsubscribe(d.Name, d.Push.Endpoint)
			}
			if err != nil {
				p.logf("%s was not told: %v", d.Name, err)
			}
		})
	}
	sending.Wait()
}

func (p Pusher) logf(format string, args ...any) {
	if p.Log != nil {
		fmt.Fprintf(p.Log, "push: "+format+"\n", args...)
	}
}
