package bridgelist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/things-go/go-socks5"

	"socks-bridge/internal/tor"
)

func bridge(n int) string {
	return fmt.Sprintf("obfs4 203.0.113.%d:443 %040X cert=AAAA iat-mode=0", n, n)
}

func bridges(from, to int) (out []string) {
	for n := from; n <= to; n++ {
		out = append(out, bridge(n))
	}
	return
}

// reply is what the server says when everything is fine.
func reply(lines ...string) string {
	half := len(lines) / 2
	quoted := func(lines []string) string { data, _ := json.Marshal(lines); return string(data) }
	return `{"settings":[{"bridges":{"type":"a","source":"bridgedb","bridge_strings":` + quoted(lines[:half]) +
		`}},{"bridges":{"type":"b","source":"bridgedb","bridge_strings":` + quoted(lines[half:]) + `}}],"country":"ru"}`
}

// fakeTor passes requests on to the server at address, whatever the name in them is.
type fakeTor struct {
	address string
	asked   []string // names that the client asked the proxy to connect to
	through []string // bridges with which it connected
	checked []string
	dead    func(bridge string) bool
	hang    bool
}

type keepName struct{}

func (keepName) Resolve(ctx context.Context, _ string) (context.Context, net.IP, error) {
	return ctx, nil, nil
}

func (f *fakeTor) Through(ctx context.Context, bridges []string, do func(context.Context, string) error) error {
	f.through = bridges
	if f.hang {
		<-ctx.Done()
		return context.Cause(ctx)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	go socks5.NewServer(socks5.WithResolver(keepName{}), socks5.WithDial(func(ctx context.Context, network, address string) (net.Conn, error) {
		f.asked = append(f.asked, address)
		return (&net.Dialer{}).DialContext(ctx, network, f.address)
	})).Serve(ln)
	return do(ctx, ln.Addr().String())
}

func (f *fakeTor) Responding(_ context.Context, bridges []string, _ time.Duration) ([]string, error) {
	f.checked = bridges
	return slices.DeleteFunc(slices.Clone(bridges), f.dead), nil
}

func newFresh(t *testing.T, body *string) (Fresh, *fakeTor) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if data, _ := io.ReadAll(r.Body); r.Method != http.MethodPost || string(data) != `{"country":"ru"}` {
			t.Errorf("wrong request: %s %q", r.Method, data)
		}
		io.WriteString(w, *body)
	}))
	t.Cleanup(s.Close)
	f := &fakeTor{address: s.Listener.Addr().String(), dead: func(string) bool { return false }}
	return Fresh{Path: filepath.Join(t.TempDir(), "fresh.txt"), Tor: f, source: "http://bridges.example/settings"}, f
}

func yes() bool { return true }

func TestFreshUpdate(t *testing.T) {
	var body string
	f, fake := newFresh(t, &body)
	update := func(kept, checked int, saved []string) {
		t.Helper()
		k, c, err := f.Update(context.Background(), []string{webtunnel}, yes)
		if err != nil || k != kept || c != checked {
			t.Fatalf("kept %d of %d, %v, want %d of %d", k, c, err, kept, checked)
		}
		list, err := f.Saved()
		if err != nil || !slices.Equal(list.Bridges, saved) || time.Since(list.Date) > time.Minute {
			t.Fatalf("saved %+v, %v, want %q", list, err, saved)
		}
	}
	if _, err := f.Saved(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Saved before the first update: %v", err)
	}

	body = reply(bridges(1, 8)...)
	fake.dead = func(b string) bool { return b == bridge(2) }
	update(7, 8, append(bridges(1, 1), bridges(3, 8)...))
	if !slices.Equal(fake.through, []string{webtunnel}) {
		t.Errorf("connected through %q", fake.through)
	}
	if !slices.Equal(fake.asked, []string{"bridges.example:80"}) {
		t.Errorf("the name of the server must be resolved by Tor, but the proxy was asked for %q", fake.asked)
	}

	// The next day: the new ones come first, the old ones are checked again.
	body = reply(bridges(11, 14)...)
	fake.dead = func(b string) bool { return b == bridge(3) || b == bridge(12) }
	update(9, 11, slices.Concat(bridges(11, 11), bridges(13, 14), bridges(1, 1), bridges(4, 8)))

	// There are never too many.
	body = reply(bridges(21, 28)...)
	fake.dead = func(string) bool { return false }
	update(maxFresh, 17, slices.Concat(bridges(21, 28), bridges(11, 11), bridges(13, 14), bridges(1, 1)))

	// A damaged file does not prevent getting new ones.
	os.WriteFile(f.Path, []byte("garbage"), 0o600)
	body = reply(bridges(1, 2)...)
	update(2, 2, bridges(1, 2))
}

func TestFreshUpdateFails(t *testing.T) {
	var body string
	f, fake := newFresh(t, &body)
	body = reply(bridges(1, 2)...)
	if _, _, err := f.Update(context.Background(), []string{webtunnel}, yes); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(f.Path)
	fails := func(name, want string, connected func() bool) {
		t.Helper()
		started := time.Now()
		_, _, err := f.Update(context.Background(), []string{webtunnel}, connected)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", name, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "203.0.113") {
			t.Errorf("%s: a bridge gets into the log: %v", name, err)
		}
		if after, _ := os.ReadFile(f.Path); string(after) != string(before) {
			t.Errorf("%s: the saved list has changed", name)
		}
		if d := time.Since(started); d > 5*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
	}

	body = reply(bridges(3, 4)...)
	fake.dead = func(string) bool { return true }
	fails("all bridges are silent", "none of the 4", yes)
	fake.dead = func(string) bool { return false }
	for name, c := range map[string]struct{ body, want string }{
		"refusal":     {`{"errors":[{"code":406,"detail":"Could not find country code"}]}`, `406 "Could not find country code"`},
		"no settings": {`{"settings":[],"country":"ru"}`, "no usable bridges"},
		"only bad":    {reply("meek_lite 203.0.113.1:1 x", "garbage"), "no usable bridges"},
		"web page":    {"<html>", "not clear"},
		"huge":        {strings.Repeat(" ", maxFile+1), "too large"},
	} {
		body = c.body
		fails(name, c.want, yes)
	}
	fake.hang = true
	fails("the main Tor lost its connection", errNotConnected.Error(), func() bool { return false })
}

func TestParseSettings(t *testing.T) {
	got, err := parseSettings(reply(bridge(1), "obfs4 garbage", bridge(2)+"\nHiddenServiceDir=/x", bridge(3)+` a=b\`, bridge(4)))
	if want := []string{bridge(1), bridge(4)}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestParse(t *testing.T) {
	now := day
	for text, want := range map[string]time.Time{
		"# 2026-12-31T10:20:30Z\n":        day,
		"# 2026-12-31T10:20:30Z\r\n":      day,
		"# 2027-01-01T10:20:30Z\n":        day.Add(maxAhead), // the clock is a little slow
		"# 2027-01-01T10:20:31Z\n":        {},                // the clock was wrong
		"# my bridges\n":                  {},
		"":                                {},
		"\n# 2026-12-31T10:20:30Z\n":      {},
		"# 2026-12-31T12:20:30+02:00\n\n": day,
	} {
		list, err := Parse(text+obfs4+"\r\n", now)
		if err != nil || !list.Date.Equal(want) || !slices.Equal(list.Bridges, []string{obfs4}) {
			t.Errorf("%q: got %+v, %v, want the date %v", text, list, err, want)
		}
	}
	list := List{Date: day, Bridges: []string{obfs4, webtunnel}}
	if got, err := Parse(list.text(), now); err != nil || !got.Date.Equal(day) || !slices.Equal(got.Bridges, list.Bridges) {
		t.Errorf("written %+v, read %+v, %v", list, got, err)
	}
	for _, bad := range []string{"", "# 2026-12-31T10:20:30Z\n", obfs4 + "\nobfs4 203.0.113.1:1 garbage\n"} {
		if _, err := Parse(bad, now); err == nil || strings.Contains(err.Error(), "203.0.113") {
			t.Errorf("%q: error %v", bad, err)
		}
	}
}

func TestMerge(t *testing.T) {
	// Bridges with the same address, but different parameters.
	same := func(from string) string { return bridge(9) + " from=" + from }
	initial := List{Date: day, Bridges: []string{same("installer"), bridge(1)}}
	sent := List{Date: day.Add(time.Hour), Bridges: []string{same("owner"), bridge(2)}}
	fresh := List{Date: day.Add(2 * time.Hour), Bridges: []string{same("fresh"), bridge(3)}}
	check := func(name string, want []string, lists ...List) {
		t.Helper()
		if got, err := Merge(lists...); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %q, %v, want %q", name, got, err, want)
		}
	}
	check("the usual order", []string{same("fresh"), bridge(3), bridge(2), bridge(1)}, fresh, sent, initial)
	initial.Date = day.Add(3 * time.Hour)
	check("a new installer", []string{same("installer"), bridge(1), bridge(3), bridge(2)}, fresh, sent, initial)
	sent.Date = day.Add(4 * time.Hour)
	check("a new list from the owner", []string{same("owner"), bridge(2), bridge(1), bridge(3)}, fresh, sent, initial)
	fresh.Date = time.Time{}
	check("the date is unknown", []string{same("owner"), bridge(2), bridge(1), bridge(3)}, fresh, sent, initial)
	check("only the installer", initial.Bridges, List{}, List{}, initial)
	if got, err := Merge(List{}, List{}); err == nil {
		t.Errorf("no bridges at all: %q", got)
	}
}

// The service uses the real second Tor.
var _ Tor = tor.Helper{}
