package status

import (
	"path/filepath"
	"testing"
	"time"

	"socks-bridge/internal/tor"
)

func TestWriteRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	want := Status{Version: "1.2.3.4", Address: "a.onion", Port: 1080, Phase: tor.Ready, Progress: 100,
		Updated: time.Now().UTC().Truncate(time.Second)}
	for range 2 { // the second time over an existing file
		if err := want.Write(path); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Read(path)
	if err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestSame(t *testing.T) {
	a := Status{Address: "a.onion", Progress: 10, Updated: time.Now()}
	b := a
	b.Updated = b.Updated.Add(time.Hour)
	if !a.Same(b) {
		t.Error("only the time differs, but they are considered different")
	}
	b.Progress = 20
	if a.Same(b) {
		t.Error("different progress not noticed")
	}
}
