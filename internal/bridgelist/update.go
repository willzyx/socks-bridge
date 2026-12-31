package bridgelist

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// Sources are the addresses of the file that publish.sh publishes. It is the same file on different servers:
// connections to either of them may fail in Russia while the other one works.
var Sources = []string{
	"https://raw.githubusercontent.com/willzyx/socks-bridge/bridges/bridges.txt",
	"https://api.github.com/repos/willzyx/socks-bridge/contents/bridges.txt?ref=bridges",
}

const (
	maxFile       = 64 << 10
	sourceTimeout = 30 * time.Second
)

// Updater keeps the last list from the owner in a file.
type Updater struct {
	Keys    string // from Keys
	Path    string
	Sources []string
}

// Saved returns the last list. If there has not been one yet, the error is fs.ErrNotExist.
func (u Updater) Saved() (List, error) {
	data, err := os.ReadFile(u.Path)
	if err != nil {
		return List{}, err
	}
	return Open(u.Keys, string(data))
}

// Update downloads the list and tells whether it is a new one. The connection does not go through Tor:
// the list is needed most when Tor cannot connect.
func (u Updater) Update(ctx context.Context) (updated bool, err error) {
	file, list, err := u.fetch(ctx)
	if err != nil {
		return false, err
	}
	// If the saved file is missing or damaged, its date is zero, and any list from the owner is better.
	saved, _ := u.Saved()
	// Otherwise anyone who can replace the file could bring back an old list, whose bridges are blocked already.
	// This computer's clock does not matter here: only the owner's dates are compared.
	if !list.Date.After(saved.Date) {
		return false, nil
	}
	if err := replace(u.Path, file); err != nil {
		return false, err
	}
	return true, nil
}

// replace writes the whole file at once: the computer may be switched off at any moment.
func replace(path, text string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// fetch returns the file from the first source that has a valid one. Instead of a blocked page
// a provider may return its own, so a successful reply does not mean anything yet.
func (u Updater) fetch(ctx context.Context) (string, List, error) {
	var failed []error
	for _, url := range u.Sources {
		file, err := download(ctx, url)
		if err == nil {
			var list List
			if list, err = Open(u.Keys, file); err == nil {
				return file, list, nil
			}
			err = fmt.Errorf("%s: %w", url, err)
		}
		failed = append(failed, err)
	}
	return "", List{}, errors.Join(failed...)
}

func download(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	// Without this api.github.com replies with JSON. The other server ignores it.
	req.Header.Set("Accept", "application/vnd.github.raw+json")
	return read(http.DefaultClient, req)
}

func read(client *http.Client, req *http.Request) (string, error) {
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", req.URL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFile+1))
	if err != nil {
		return "", fmt.Errorf("%s: %w", req.URL, err)
	}
	if len(data) > maxFile {
		return "", fmt.Errorf("%s: the reply is too large", req.URL)
	}
	return string(data), nil
}
