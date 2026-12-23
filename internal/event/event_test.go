package event

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/fclaude/nodwyn/internal/log"
)

// TestDecodeGivesAnEventBackAsItWasEmitted: a client reads an event off the
// wire into the type the session gave it, whichever of the kinds it is.
func TestDecodeGivesAnEventBackAsItWasEmitted(t *testing.T) {
	for _, sent := range []Event{
		{Kind: string(log.KindResultFold), Seq: 7, Payload: log.ResultFold{Seq: 3, Text: "[folded]"}},
		{Kind: string(log.KindBoxEgress), Seq: 8, Payload: log.BrowserEgress{Host: "example.com", Port: 443}},
		{Kind: Status, Payload: StatusInfo{State: "idle"}},
	} {
		raw, err := json.Marshal(sent.Payload)
		if err != nil {
			t.Fatal(err)
		}
		got, ok, err := Decode(sent.Kind, sent.Seq, raw)
		if err != nil || !ok || !reflect.DeepEqual(got, sent) {
			t.Errorf("Decode(%s) = %#v, %v, %v; want %#v", sent.Kind, got, ok, err, sent)
		}
	}
	if _, ok, err := Decode("a.later.kind", 1, json.RawMessage(`{}`)); ok || err != nil {
		t.Errorf("a kind of a later version: ok %v, %v; want it left out", ok, err)
	}
	if _, ok, err := Decode(Status, 0, json.RawMessage(`{"State":3}`)); ok || err == nil {
		t.Error("a payload of another shape was read")
	}
}
