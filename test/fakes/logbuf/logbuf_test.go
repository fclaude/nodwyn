package logbuf

import (
	"strings"
	"sync"
	"testing"
)

// A session writes its log while a test reads it: under the race detector
// this fails on a bytes.Buffer, which is what the tests used before.
func TestABufferIsReadWhileItIsWritten(t *testing.T) {
	var b Buffer
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			if _, err := b.Write([]byte("line\n")); err != nil {
				t.Error(err)
			}
		}
	}()
	for i := 0; i < 200; i++ {
		if s := b.String(); len(s)%5 != 0 {
			t.Fatalf("a read saw part of a write: %q", s)
		}
		_ = b.Bytes()
	}
	wg.Wait()
	if got := strings.Count(b.String(), "line\n"); got != 200 {
		t.Fatalf("%d lines were kept, 200 were written", got)
	}
}

// Bytes is a copy: what a test holds does not change under a later write.
func TestBytesIsACopy(t *testing.T) {
	var b Buffer
	if _, err := b.Write([]byte("one")); err != nil {
		t.Fatal(err)
	}
	held := b.Bytes()
	if _, err := b.Write([]byte("two")); err != nil {
		t.Fatal(err)
	}
	held = append(held, '!')
	if string(held) != "one!" || b.String() != "onetwo" {
		t.Fatalf("held %q, buffer %q", held, b.String())
	}
}
