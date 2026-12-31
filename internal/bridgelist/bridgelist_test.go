package bridgelist

import (
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"socks-bridge/internal/clientauth"
)

const (
	obfs4     = "obfs4 203.0.113.45:4432 0123456789ABCDEF0123456789ABCDEF0123D78C cert=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA iat-mode=0"
	webtunnel = "webtunnel [2001:db8::1]:443 89ABCDEF0123456789ABCDEF0123456789ABCDEF url=https://example.com/path ver=0.0.5"
)

var day = time.Date(2026, 12, 31, 10, 20, 30, 0, time.UTC)

func newKeys(t *testing.T) (private, keys string) {
	t.Helper()
	private, _, err := clientauth.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if keys, err = Keys(private); err != nil {
		t.Fatal(err)
	}
	return private, keys
}

func seal(t *testing.T, private, bridges string, date time.Time) string {
	t.Helper()
	file, _, err := Seal(private, bridges, date)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestSealAndOpen(t *testing.T) {
	private, keys := newKeys(t)
	file := seal(t, private+"\n", "# comment\n"+obfs4+"\r\n"+webtunnel+"\n", day.Add(time.Millisecond))
	if raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(file)); strings.Contains(string(raw), "203.0.113.45") {
		t.Error("the file is not encrypted")
	}
	list, err := Open(keys+"\n", file)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Date.Equal(day) || !slices.Equal(list.Bridges, []string{obfs4, webtunnel}) {
		t.Errorf("got %+v", list)
	}
}

func TestSealRejectsBadBridges(t *testing.T) {
	private, _ := newKeys(t)
	for _, bad := range []string{"", "# nothing\n", obfs4 + "\nobfs4 garbage\n"} {
		if _, _, err := Seal(private, bad, day); err == nil {
			t.Errorf("sealed %q", bad)
		}
	}
}

func TestOpenRejects(t *testing.T) {
	private, keys := newKeys(t)
	stranger, _ := newKeys(t)
	good := seal(t, private, obfs4, day)

	raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(good))
	for i := range raw {
		changed := slices.Clone(raw)
		changed[i] ^= 1
		if _, err := Open(keys, base64.StdEncoding.EncodeToString(changed)); err == nil {
			t.Fatalf("accepted with byte %d changed", i)
		}
	}
	for name, file := range map[string]string{
		"empty":                "",
		"a web page":           "<html><body>Blocked</body></html>",
		"cut short":            base64.StdEncoding.EncodeToString(raw[:len(raw)-1]),
		"signature only":       base64.StdEncoding.EncodeToString(raw[:64]),
		"signed by a stranger": seal(t, stranger, obfs4, day),
	} {
		if _, err := Open(keys, file); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Open("", good); err == nil {
		t.Error("accepted without keys")
	}
}

// The installed programs must understand new files. If this test fails, they no longer do: do not update
// the sample, undo the change in the format or in the labels of the keys.
func TestFormatIsStable(t *testing.T) {
	const private = "O4DW2CTTDCSX2PC4C3AXEURGMRO4YTBPSLV4BGJKYF35XIO3SLBA"
	const wantKeys = "I48VTJ+XPeQYBXr9cMwbp3jkluqZTugsCzno8pe7DyJkPf2CgCrl13uKzHMMMRDnrrAb2sNb9xDhADywUNSfSg=="
	const file = "66FUjfM1TzHXQa5D1BWTvTPhTciM11T8SksZIrwHp9PhIgKtBWMrWsXNJGL2ghHKPEvVB2CV6HbTpUv6GvAVCXM8HYvFsB+5AMT7" +
		"CIvkr3BfjCysJrC5RmPlLbqb1jhFguvYt10XU9xHzKsIJ3RSZnyIlebd79FWUstg8kVuIbvDSAvWG2sjtTrEnk/yRZ4WJBWnq9Um" +
		"yZBSS2dQpV+m8bGRFOamK0Va6V9d/qME0SFcKG3F7DDQ2SrAU9HkYBgIh7x6gYm+/tlhrO8Xq4rwMw9oHdxA0Xc34twzV2RiBnjG" +
		"QQUUsq4XGstrVcmGmVyHC1/MR/O++Wvn2y//AaJdNs3cuPGNBA7jNe1v5AS4wQsQ6k6HZ0HPhkniqTIMQBCKrDWmTWV16Czb617F" +
		"/gvWu70SwYHi2FJJt8N1sCZdlsosxoxTTlKPlAe69UaB40U="
	if keys, err := Keys(private); err != nil || keys != wantKeys {
		t.Errorf("Keys: %s, %v", keys, err)
	}
	list, err := Open(wantKeys, file)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Date.Equal(day) || !slices.Equal(list.Bridges, []string{obfs4, webtunnel}) {
		t.Errorf("got %+v", list)
	}
}

// serve publishes whatever *body holds.
func serve(t *testing.T, body *string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if *body == "" {
			http.NotFound(w, nil)
			return
		}
		w.Write([]byte(*body))
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestUpdate(t *testing.T) {
	private, keys := newKeys(t)
	stranger, _ := newKeys(t)
	var first, second string
	u := Updater{Keys: keys, Path: filepath.Join(t.TempDir(), "sent.txt"),
		Sources: []string{serve(t, &first), serve(t, &second)}}

	expect := func(name string, updated, failed bool, saved time.Time) {
		t.Helper()
		got, err := u.Update(context.Background())
		if got != updated || (err != nil) != failed {
			t.Errorf("%s: updated %v, error %v", name, got, err)
		}
		if list, _ := u.Saved(); !list.Date.Equal(saved) {
			t.Errorf("%s: the list of %v is saved, expected %v", name, list.Date, saved)
		}
	}

	if _, err := u.Saved(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Saved before the first list: %v", err)
	}
	expect("nothing is published", false, true, time.Time{})

	first = seal(t, private, obfs4, day)
	expect("the first list", true, false, day)
	expect("the same list", false, false, day)

	first = seal(t, stranger, webtunnel, day.Add(time.Hour))
	expect("a stranger's list", false, true, day)
	first = seal(t, private, webtunnel, day.Add(-time.Hour))
	expect("an old list", false, false, day)

	// The first source is blocked, the second one works.
	first = "<html>Blocked</html>"
	second = seal(t, private, webtunnel, day.Add(2*time.Hour))
	expect("the second source", true, false, day.Add(2*time.Hour))
	first = strings.Repeat("A", maxFile+1)
	second = ""
	expect("a huge reply", false, true, day.Add(2*time.Hour))

	// A damaged file does not prevent getting the list again.
	os.WriteFile(u.Path, []byte("garbage"), 0o600)
	first = seal(t, private, obfs4, day)
	expect("after the file is damaged", true, false, day)
}

func TestUpdateStopsAtOnce(t *testing.T) {
	_, keys := newKeys(t)
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer s.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	started := time.Now()
	u := Updater{Keys: keys, Path: filepath.Join(t.TempDir(), "sent.txt"), Sources: []string{s.URL, s.URL}}
	if _, err := u.Update(ctx); err == nil {
		t.Error("no error")
	}
	if d := time.Since(started); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}
