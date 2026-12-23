package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/fclaude/nodwyn/internal/frontend/rpc"
)

// The first model, asked for in the terminal: nodwyn alone, with none set up,
// used to print a table to paste into config.toml. It asks what the console's
// first run asks and saves it with the same methods, so the daemon checks and
// writes it, and a key goes to the keychain and never to the file.

// places are where a first model may be, as the console's presets are
// (models.js), the ones a person starts with.
var places = []struct {
	label, provider, url, dialect string
	key                           bool
}{
	{"Ollama, on this computer or another", "ollama", "http://localhost:11434", "", false},
	{"Anthropic", "anthropic", "https://api.anthropic.com/v1", "", true},
	{"OpenAI", "openai", "https://api.openai.com/v1", "responses", true},
	{"OpenRouter", "openai", "https://openrouter.ai/api/v1", "", true},
	{"another server with chat completions", "openai", "", "", true},
}

// listedModels is how many of a server's models are listed to pick from.
const listedModels = 30

// prompter asks one thing in the terminal: ask for a line, secret for one
// that is not shown.
type prompter struct {
	ask    func(prompt string) (string, error)
	secret func(prompt string) ([]byte, error)
	out    io.Writer
}

// terminalPrompter asks on standard input, which is a terminal. A terminal
// hands over one line at a time, so nothing typed after it is kept from
// line mode, which reads the same input next.
func terminalPrompter() prompter {
	in := bufio.NewReader(os.Stdin)
	return prompter{
		ask: func(prompt string) (string, error) {
			fmt.Fprint(os.Stderr, prompt)
			line, err := in.ReadString('\n')
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(line), nil
		},
		secret: func(prompt string) ([]byte, error) { return readPassphraseFrom(os.Stdin, os.Stderr, prompt) },
		out:    os.Stderr,
	}
}

// setUpModel asks where the first model is, for its key and which it is, and
// makes it the default for new tasks.
func setUpModel(ctx context.Context, socket string, p prompter) error {
	client, err := rpc.Dial(ctx, socket)
	if err != nil {
		return err
	}
	defer client.Close()
	fmt.Fprintln(p.out, "No model is set up yet. Where is the one to use?")
	for i, place := range places {
		fmt.Fprintf(p.out, "  %d  %s\n", i+1, place.label)
	}
	choice, err := p.number("Number [1]: ", len(places), 1)
	if err != nil {
		return err
	}
	place := places[choice-1]
	for {
		address, err := p.address(place.url)
		if err != nil {
			return err
		}
		server, err := p.saveProvider(ctx, client, socket, place.provider, place.dialect, address, place.key)
		if err != nil {
			fmt.Fprintln(p.out, "Not saved:", err)
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				return err
			}
			continue
		}
		model, err := p.model(ctx, client, server)
		if err != nil {
			return err
		}
		if model == "" {
			continue
		}
		return saveDefault(ctx, client, p.out, server, model)
	}
}

// number asks for one of n, with a default for an empty answer.
func (p prompter) number(prompt string, n, or int) (int, error) {
	for {
		line, err := p.ask(prompt)
		if err != nil {
			return 0, err
		}
		if line == "" {
			return or, nil
		}
		if i, err := strconv.Atoi(line); err == nil && i >= 1 && i <= n {
			return i, nil
		}
		fmt.Fprintf(p.out, "A number from 1 to %d.\n", n)
	}
}

// address asks for the server's address, or takes the one it is known by.
func (p prompter) address(known string) (string, error) {
	prompt := "Address, with /v1 where the server has it: "
	if known != "" {
		prompt = "Address [" + known + "]: "
	}
	for {
		line, err := p.ask(prompt)
		if err != nil || line != "" {
			return line, err
		}
		if known != "" {
			return known, nil
		}
	}
}

// saveProvider asks for the key where one is taken, saves the server and
// returns its name in the settings.
func (p prompter) saveProvider(ctx context.Context, client *rpc.Client, socket, provider, dialect, address string, takesKey bool) (string, error) {
	params := map[string]string{"provider": provider, "url": address}
	if dialect != "" {
		params["dialect"] = dialect
	}
	if takesKey {
		where := address
		if u, err := url.Parse(address); err == nil && u.Host != "" {
			where = u.Host
		}
		key, err := p.secret("API key for " + where + " (not shown; Enter for none): ")
		if err != nil {
			return "", err
		}
		defer clear(key)
		if len(key) > 0 {
			if err := p.openKeychain(ctx, client, socket); err != nil {
				return "", err
			}
			params["api_key"] = strings.TrimSpace(string(key))
		}
	}
	var saved struct {
		Servers []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"servers"`
	}
	if err := client.Call(ctx, "settings.provider.write", params, &saved); err != nil {
		return "", err
	}
	for _, s := range saved.Servers {
		if s.Name != "" && strings.TrimRight(s.URL, "/") == strings.TrimRight(address, "/") {
			return s.Name, nil
		}
	}
	return "", fmt.Errorf("%s was saved, but is not among the servers", address)
}

// openKeychain makes the keychain the key is kept in, or unlocks it.
func (p prompter) openKeychain(ctx context.Context, client *rpc.Client, socket string) error {
	var status struct {
		Exists   bool `json:"exists"`
		Unlocked bool `json:"unlocked"`
	}
	if err := client.Call(ctx, "keychain.status", struct{}{}, &status); err != nil {
		return err
	}
	if status.Exists && !status.Unlocked {
		if err := unlockDaemon(ctx, socket, p.secret, p.out); err != nil {
			return err
		}
		if err := client.Call(ctx, "keychain.status", struct{}{}, &status); err != nil {
			return err
		}
		if !status.Unlocked {
			return errors.New("a key needs the keychain unlocked")
		}
	}
	if status.Exists {
		return nil
	}
	fmt.Fprintln(p.out, "Keys are kept in an encrypted keychain. Choose a passphrase of at least 8 characters that you'll remember: nodwyn can't recover it.")
	for {
		pass, err := p.secret("new keychain passphrase: ")
		if err != nil {
			return err
		}
		again, err := p.secret("again: ")
		if err != nil {
			return err
		}
		if string(pass) != string(again) {
			fmt.Fprintln(p.out, "The two passphrases differ.")
			continue
		}
		err = client.Call(ctx, "keychain.create", map[string]string{"passphrase": string(pass)}, nil)
		clear(pass)
		clear(again)
		if err == nil {
			return nil
		}
		fmt.Fprintln(p.out, "keychain:", err)
	}
}

// model asks which of the server's models to use, by number or name; ""
// is to give the address and the key again, since a server that lists nothing
// is often one of them mistyped.
func (p prompter) model(ctx context.Context, client *rpc.Client, server string) (string, error) {
	var offered []string
	if err := client.Call(ctx, "models.offered", map[string]string{"server": server}, &offered); err != nil {
		fmt.Fprintln(p.out, err)
		return p.ask("Name of the model (Enter to give the address and key again): ")
	}
	if len(offered) == 0 {
		return p.ask("The server lists no models. Name of the model (Enter to give the address and key again): ")
	}
	for i, name := range offered[:min(len(offered), listedModels)] {
		fmt.Fprintf(p.out, "  %2d  %s\n", i+1, name)
	}
	if more := len(offered) - listedModels; more > 0 {
		fmt.Fprintf(p.out, "      and %d more: type the name\n", more)
	}
	for {
		line, err := p.ask("Model, by number or name: ")
		if err != nil {
			return "", err
		}
		if i, err := strconv.Atoi(line); err == nil {
			if i >= 1 && i <= min(len(offered), listedModels) {
				return offered[i-1], nil
			}
			fmt.Fprintln(p.out, "No model has that number.")
			continue
		}
		if line != "" {
			return line, nil
		}
	}
}

// saveDefault adds the model and makes it the default for new tasks.
func saveDefault(ctx context.Context, client *rpc.Client, out io.Writer, server, model string) error {
	var saved struct {
		ConfigFile string `json:"config_file"`
		Choices    []struct {
			Name   string `json:"name"`
			Server string `json:"server"`
			Model  string `json:"model"`
		} `json:"choices"`
	}
	if err := client.Call(ctx, "settings.model.write", map[string]string{"server": server, "model": model}, &saved); err != nil {
		return err
	}
	for _, c := range saved.Choices {
		if c.Server == server && c.Model == model {
			if err := client.Call(ctx, "settings.control.write", map[string]string{"name": c.Name}, nil); err != nil {
				return err
			}
			fmt.Fprintf(out, "%s is the default for new tasks, in %s. nodwyn app changes it, under Settings, Models.\n", model, saved.ConfigFile)
			return nil
		}
	}
	return fmt.Errorf("%s was saved, but is not in the list of models: choose it in nodwyn app, under Settings, Models", model)
}
