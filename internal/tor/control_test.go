package tor

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fakeControl replies like Tor's control port and records the commands.
func fakeControl(t *testing.T, replies map[string]string) (dir string, commands func() []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, controlPortFile), []byte("PORT="+ln.Addr().String()+"\n"), 0o600)
	os.WriteFile(filepath.Join(dir, cookieFile), []byte{0x01, 0xab}, 0o600)
	done := make(chan []string, 1)
	go func() {
		var got []string
		defer func() { done <- got }()
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for in := bufio.NewScanner(conn); in.Scan(); {
			got = append(got, in.Text())
			reply := replies[in.Text()]
			if reply == "" {
				reply = "250 OK\r\n"
			}
			conn.Write([]byte(reply))
		}
	}()
	return dir, func() []string { ln.Close(); return <-done }
}

func TestHalt(t *testing.T) {
	dir, commands := fakeControl(t, nil)
	if err := Halt(dir); err != nil {
		t.Fatal(err)
	}
	want := []string{"AUTHENTICATE 01ab", "RESETCONF HiddenServiceDir HiddenServicePort", "SIGNAL HALT"}
	if got := commands(); !slices.Equal(got, want) {
		t.Fatalf("commands %q, want %q", got, want)
	}
}

func TestHaltErrors(t *testing.T) {
	if Halt(t.TempDir()) == nil {
		t.Error("the port file is missing, but there is no error")
	}
	dir, _ := fakeControl(t, map[string]string{"AUTHENTICATE 01ab": "515 Authentication failed\r\n"})
	if Halt(dir) == nil {
		t.Error("wrong password, but there is no error")
	}
}
