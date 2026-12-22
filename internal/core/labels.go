package core

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/fclaude/brote/scheme"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/loop"
	"github.com/fclaude/nodwyn/internal/prim"
)

// Labels (ADR 71). A person labels a folder, and a model asked anything by a
// task that can read it must carry the label too. The loop refuses a request
// to any other as it is about to be sent (loop.allowed); what is here says
// which labels hold, picks models that carry them, and, for the label "local",
// closes the ways out that are not a model's.

// taskLabels are the labels every model the task asks must carry, and the
// config a model's own labels are read from. They only grow while the task
// lives, and across its resumes.
type taskLabels struct {
	mu sync.RWMutex
	// folder are the labels, sorted.
	folder []string
	// models is the daemon's config when a label was last edited, nil until
	// one is: which labels a model carries follows Settings.
	models *config.Config
}

// Labels are the labels every model this task asks must carry.
func (s *Session) Labels() []string {
	s.labels.mu.RLock()
	defer s.labels.mu.RUnlock()
	return slices.Clone(s.labels.folder)
}

// adoptLabels adds labels to the task's, and says whether any was new.
func (s *Session) adoptLabels(labels []string) bool {
	s.labels.mu.Lock()
	defer s.labels.mu.Unlock()
	all := slices.Concat(s.labels.folder, labels)
	slices.Sort(all)
	all = slices.Compact(all)
	grew := len(all) > len(s.labels.folder)
	s.labels.folder = all
	return grew
}

// RefreshLabels takes up a label the task's folder, or one it can read, was
// given while the task is open. One taken off stays: what the task read under
// it is in its conversation.
func (s *Session) RefreshLabels() error {
	ws, err := config.LoadWorkspace(s.registry(), s.project())
	if err != nil {
		return err
	}
	if !s.adoptLabels(ws.Labels) {
		return nil
	}
	return s.recordLabels()
}

// registry is where the person's folders are named, "" for a session with no
// config directory.
func (s *Session) registry() string {
	if s.opts.Paths.ConfigDir == "" {
		return ""
	}
	return config.RegistryFile(s.opts.Paths)
}

func (s *Session) recordLabels() error {
	labels := s.Labels()
	if len(labels) == 0 {
		return nil
	}
	_, err := s.Record(log.KindSessionLabels, log.SessionLabels{Labels: labels})
	return err
}

// lastLabels are the labels the log last recorded for this task.
func lastLabels(events []log.Event) []string {
	for i := len(events) - 1; i >= 0; i-- {
		var rec log.SessionLabels
		if events[i].Kind == log.KindSessionLabels && events[i].Decode(&rec) == nil {
			return rec.Labels
		}
	}
	return nil
}

// labelsOf are the labels of the model m, resolved, that this task knows by
// name: as config.toml gave them when it opened, or as Settings has edited
// them since.
func (s *Session) labelsOf(name string, m config.Model) []string {
	s.labels.mu.RLock()
	edited := s.labels.models
	s.labels.mu.RUnlock()
	if edited == nil {
		return s.opts.Config.LabelsOf(m)
	}
	return edited.LabelsAt(name, m)
}

// SetLabels gives the task's models the labels c holds now, so a label edited
// in Settings reaches a task that is already open. Only labels move: where a
// model's requests go, and the tools offered, are fixed for the session. An
// entry that names another model by now gives its labels to that one alone.
func (s *Session) SetLabels(c config.Config) {
	s.labels.mu.Lock()
	s.labels.models = &c
	s.labels.mu.Unlock()
	labels := make(map[string][]string, len(s.opts.Config.Models)+1)
	for name, m := range s.opts.Config.Models {
		labels[name] = s.labelsOf(name, s.opts.Config.Resolve(m))
	}
	s.mu.Lock()
	name, m := s.opts.Model.Name, s.model
	s.mu.Unlock()
	labels[loop.ControlModel] = s.labelsOf(name, m)
	s.loop.SetLabels(labels)
}

// mismatch says why the task may not ask m, known by name: it lacks a label
// of the task's. Nil when it may.
func (s *Session) mismatch(name string, m config.Model) error {
	missing := loop.Missing(s.Labels(), s.labelsOf(name, m))
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("this folder is labelled %s and %s is not: choose a model with the label, or give it to this one in Settings › Models", strings.Join(missing, " and "), m.Model)
}

// matching are the configured models that carry the task's labels and can be
// asked, by name.
func (s *Session) matching() []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(s.opts.Config.Models)) {
		m := s.opts.Config.Resolve(s.opts.Config.Models[name])
		if name != loop.ControlModel && s.reachable(name, m) == nil {
			out = append(out, name)
		}
	}
	return out
}

// matchModel settles which model a task in a labelled folder talks to. One a
// person named must carry the labels. The default is nobody's word on this
// folder, so when it does not carry them the first model that does is asked
// instead. A resumed conversation is never handed to another model: it opens,
// to be read, and asks no turn until a model is chosen (modelLost).
func (s *Session) matchModel() error {
	if len(s.Labels()) == 0 || s.modelLost != "" {
		return nil
	}
	c := s.opts.Model
	why := s.mismatch(c.Name, s.model)
	switch {
	case why == nil:
		return nil
	case s.resumed:
		s.modelLost = why.Error()
		s.note("No turn will be asked until a model is chosen: " + s.modelLost + ".")
		return nil
	case c.Name != loop.ControlModel:
		return fmt.Errorf("core: %w", why)
	}
	names := s.matching()
	if len(names) == 0 {
		return fmt.Errorf("core: this folder is labelled %s and no model that can be asked is: label one in Settings › Models", strings.Join(s.Labels(), " and "))
	}
	s.opts.Model = ModelChoice{Name: names[0], Actor: c.Actor}
	var err error
	s.model, s.effort, err = resolveChoice(s.opts.Config, s.opts.Model)
	return err
}

// labelledDelegates are the models a task in a labelled folder may hand work
// to: every one that carries its labels but the one it talks to. The label is
// the person's word that the folder's work may go there, so nothing is ticked
// for each task.
func (s *Session) labelledDelegates() []string {
	return slices.DeleteFunc(s.matching(), func(name string) bool {
		return s.opts.Config.SameModel(s.opts.Config.Models[name], s.model)
	})
}

// staysLocal is whether nothing of the task may leave the person's machines.
func (s *Session) staysLocal() bool {
	s.labels.mu.RLock()
	defer s.labels.mu.RUnlock()
	return slices.Contains(s.labels.folder, config.LabelLocal)
}

// localWhy is what every refusal of a way out says: that nobody will be asked,
// so the model does the work with what is here.
const localWhy = "this folder is labelled local, so its tasks reach no network and nobody is asked; work with what is on this computer"

// refuseHost is the network's answer to a connection of the task's, asked by
// its proxies before their lists: none leaves a task that stays local.
func (s *Session) refuseHost(string) string {
	if s.staysLocal() {
		return localWhy
	}
	return ""
}

// leaves refuses a primitive that would take something of a local task off
// this computer. A primitive says so itself (Meta.Egress), whoever wrote it.
// What the task's browser and a local server do on the network goes through a
// proxy that asks refuseHost, or none; a server allowed hosts of its own has a
// proxy that does not, so it is refused here.
func (s *Session) leaves(p *scheme.Prim) error {
	if !s.staysLocal() {
		return nil
	}
	m := p.Meta
	if m.Egress && m.EgressHost != browserDest && (!m.EgressContained || len(m.EgressOnward) > 0) {
		return &scheme.Denied{Prim: p.Name, Reason: localWhy}
	}
	// A task the label reached while it was open may have its commands
	// outside the box, or in a container whose hosts were fixed before.
	if prim.BoxedPrims[p.Name] && s.boxErr == nil && !s.openedLocal && (s.box == nil || s.opts.Config.Box.Backend == config.BoxContainer) {
		return &scheme.Denied{Prim: p.Name, Reason: "this folder was labelled local after the task opened, and its commands could still reach the network: close the task and open it again"}
	}
	return nil
}

// errLocalSandbox refuses sandbox mode in a local folder: there the machine is
// the box, and nothing of nodwyn's stands between a command and its network.
var errLocalSandbox = errors.New("core: this folder is labelled local, and in sandbox mode commands use the machine's own network: run it without --sandbox")
