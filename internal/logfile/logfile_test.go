package logfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	l, err := Open(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, s := range []string{"11111\n", "22222\n", "33333\n"} {
		if _, err := l.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{path: "33333\n", path + ".old": "22222\n"} {
		if got, _ := os.ReadFile(name); string(got) != want {
			t.Errorf("%s: %q, want %q", filepath.Base(name), got, want)
		}
	}
}

func TestAppendsAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	for _, s := range []string{"a", "b"} {
		l, err := Open(path, 100)
		if err != nil {
			t.Fatal(err)
		}
		l.Write([]byte(s))
		l.Close()
	}
	if got, _ := os.ReadFile(path); string(got) != "ab" {
		t.Fatalf("got %q", got)
	}
}
