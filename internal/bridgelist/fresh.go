package bridgelist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"socks-bridge/internal/tor"
)

// The server from which Tor Browser gets its bridges, the same as in bridges.sh. For each request that comes from another
// network, and every day, the bridges are different.
const freshSource = "https://bridges.torproject.org/moat/circumvention/settings"

const (
	freshTimeout = 10 * time.Minute // for everything together
	fetchTimeout = 2 * time.Minute
	// Bridges that work respond in less than a minute, Snowflake is the slowest.
	respondWait = 3 * time.Minute
	// Tor connects to all its bridges at once, so there must not be too many.
	maxFresh = 12
)

var errNotConnected = errors.New("the connection of the main Tor is gone")

// Tor is the second Tor, see tor.Helper.
type Tor interface {
	Through(ctx context.Context, bridges []string, do func(ctx context.Context, socks string) error) error
	Responding(ctx context.Context, bridges []string, wait time.Duration) ([]string, error)
}

// Fresh keeps a supply of bridges that the program finds itself. They are checked from this very computer in advance,
// so that when the old ones get blocked, there is something to replace them with.
type Fresh struct {
	Path string
	Tor  Tor

	source string // used in tests instead of freshSource
}

// Saved returns the supply. If there is none yet, the error is fs.ErrNotExist.
func (f Fresh) Saved() (List, error) {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return List{}, err
	}
	return Parse(string(data), time.Now())
}

// Update renews the supply and returns how many bridges it has now and out of how many they were chosen.
//
// The bridges are those of the main Tor: the second one connects through them. As soon as connected says that the main
// Tor has lost its connection, Update stops: the main Tor must not have to share the network with anyone then.
func (f Fresh) Update(ctx context.Context, bridges []string, connected func() bool) (kept, checked int, err error) {
	ctx, cancel := context.WithTimeout(ctx, freshTimeout)
	defer cancel()
	ctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !connected() {
					abort(errNotConnected)
				}
			}
		}
	}()

	var found []string
	err = f.Tor.Through(ctx, bridges, func(ctx context.Context, socks string) (err error) {
		found, err = f.fetch(ctx, socks)
		return err
	})
	if err != nil {
		return 0, 0, fmt.Errorf("cannot get fresh bridges: %w", err)
	}
	// The ones from the last time are checked again, some may have been blocked since then.
	saved, _ := f.Saved()
	all, err := tor.ParseBridges(strings.Join(append(found, saved.Bridges...), "\n"))
	if err != nil {
		return 0, 0, errors.New("the fresh bridges are not usable")
	}
	alive, err := f.Tor.Responding(ctx, all, respondWait)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot check the fresh bridges: %w", err)
	}
	if len(alive) == 0 {
		return 0, 0, fmt.Errorf("none of the %d fresh bridges responds", len(all))
	}
	alive = alive[:min(len(alive), maxFresh)]
	return len(alive), len(all), replace(f.Path, List{Date: time.Now(), Bridges: alive}.text())
}

// fetch asks the server for bridges through Tor.
func (f Fresh) fetch(ctx context.Context, socks string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	source := f.source
	if source == "" {
		source = freshSource
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, source, strings.NewReader(`{"country":"ru"}`))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/vnd.api+json")
	// The name of the server is resolved by Tor: the client passes it to a SOCKS5 proxy as is.
	client := &http.Client{Transport: &http.Transport{
		Proxy:             http.ProxyURL(&url.URL{Scheme: "socks5", Host: socks}),
		DisableKeepAlives: true,
	}}
	text, err := read(client, req)
	if err != nil {
		return nil, err
	}
	return parseSettings(text)
}

// parseSettings gets the bridges from the reply of the server. Errors come with the status 200 too.
func parseSettings(text string) ([]string, error) {
	var reply struct {
		Settings []struct {
			Bridges struct {
				Lines []string `json:"bridge_strings"`
			} `json:"bridges"`
		} `json:"settings"`
		Errors []struct {
			Code   int    `json:"code"`
			Detail string `json:"detail"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return nil, fmt.Errorf("the reply of the server is not clear: %w", err)
	}
	if len(reply.Errors) > 0 {
		return nil, fmt.Errorf("the server refused: %d %q", reply.Errors[0].Code, reply.Errors[0].Detail)
	}
	var out []string
	for _, s := range reply.Settings {
		for _, line := range s.Bridges.Lines {
			// Of a type that this version does not know, for example. The rest will do.
			if good, err := tor.ParseBridges(line); err == nil {
				out = append(out, good...)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("there are no usable bridges in the reply of the server")
	}
	return out, nil
}
