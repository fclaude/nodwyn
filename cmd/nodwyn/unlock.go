package main

import (
	"context"
	"fmt"
	"io"

	"github.com/fclaude/nodwyn/internal/frontend/rpc"
)

// unlockDaemon asks for the keychain's passphrase when the daemon has it
// locked, as the console's unlock form does, so the tasks it serves can use
// their credentials: a daemon nodwyn app started, or one whose keychain was
// sealed again elsewhere. keychain.unlock is a method for this computer,
// and the socket is this computer's. An empty answer leaves it locked.
func unlockDaemon(ctx context.Context, socket string, read func(prompt string) ([]byte, error), out io.Writer) error {
	c, err := rpc.Dial(ctx, socket)
	if err != nil {
		return err
	}
	defer c.Close()
	var status struct {
		Exists   bool `json:"exists"`
		Unlocked bool `json:"unlocked"`
	}
	if err := c.Call(ctx, "keychain.status", struct{}{}, &status); err != nil {
		return err
	}
	if !status.Exists || status.Unlocked {
		return nil
	}
	for attempt := 0; attempt < 3; attempt++ {
		pass, err := read("keychain passphrase (Enter leaves it locked): ")
		if err != nil {
			return err
		}
		if len(pass) == 0 {
			fmt.Fprintln(out, "keychain: left locked; tasks have no credentials until it is unlocked here or in the console")
			return nil
		}
		err = c.Call(ctx, "keychain.unlock", map[string]string{"passphrase": string(pass)}, nil)
		clear(pass)
		if err == nil {
			return nil
		}
		fmt.Fprintln(out, "keychain:", err)
	}
	return fmt.Errorf("keychain: could not unlock")
}
