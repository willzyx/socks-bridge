package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, text string) (Settings, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func TestLoad(t *testing.T) {
	got, err := load(t, "\ufeff# for testing\r\nfresh_period = 2m\r\n\r\nrecover_after=30s\r\n"+
		"bridge_source = http://10.0.2.2:8000/bridges.txt\r\nbridge_source = https://example.com/a?b=c\r\n")
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Schedule.FreshPeriod = 2 * time.Minute
	want.Timing.RecoverAfter = 30 * time.Second
	want.BridgeSources = []string{"http://10.0.2.2:8000/bridges.txt", "https://example.com/a?b=c"}
	want.Changed = []string{"fresh_period=2m", "recover_after=30s",
		"bridge_source=http://10.0.2.2:8000/bridges.txt", "bridge_source=https://example.com/a?b=c"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Normally there is no file, and the service must work with these numbers.
func TestDefault(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "missing.txt"))
	if err != nil || !reflect.DeepEqual(got, Default()) || got.Changed != nil {
		t.Errorf("got %+v, %v", got, err)
	}
	for name, delay := range got.delays() {
		if *delay <= 0 {
			t.Errorf("%s is %v", name, *delay)
		}
	}
	if len(got.BridgeSources) == 0 || got.Schedule.FreshPeriod < time.Hour || got.Schedule.OwnerAfter < 10*time.Minute || got.Timing.RecoverAfter < time.Minute {
		t.Errorf("these look like settings for testing: %+v", got)
	}
}

// A delay that cannot be set from the file is easy to forget when adding a new one.
func TestEveryDelayHasName(t *testing.T) {
	var s Settings
	var named []uintptr
	for _, delay := range s.delays() {
		named = append(named, reflect.ValueOf(delay).Pointer())
	}
	var check func(v reflect.Value, path string)
	check = func(v reflect.Value, path string) {
		for i := range v.NumField() {
			field, name := v.Field(i), path+v.Type().Field(i).Name
			if field.Type() == reflect.TypeFor[time.Duration]() {
				if !slices.Contains(named, field.Addr().Pointer()) {
					t.Errorf("%s cannot be set from the file", name)
				}
			} else if field.Kind() == reflect.Struct {
				check(field, name+".")
			}
		}
	}
	check(reflect.ValueOf(&s).Elem(), "")
}

func TestMistakes(t *testing.T) {
	for _, bad := range []string{
		"lost_after = 5", "lost_after = 0s", "lost_after = -1m", "lost_after", "lost_after =",
		"no_such_thing = 1m", "bridge_source = bridges.txt", "bridge_source = file:///c:/bridges.txt", "garbage",
	} {
		got, err := load(t, "fresh_period = 1m\n"+bad+"\n")
		if err == nil {
			t.Errorf("%q: accepted", bad)
		} else if strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: the error does not fit into a line of the log: %v", bad, err)
		}
		if !reflect.DeepEqual(got, Default()) {
			t.Errorf("%q: the settings are not the default ones: %+v", bad, got)
		}
	}
}
