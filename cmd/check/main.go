// check tests Socks Bridge from the outside: connects to it through Tor and compares the addresses.
//
//	check -address X.onion [host:port ...]
//
// Needs a running Tor with the client key. It will try to open the listed hosts through the home computer.
// curl will not do: it does not support two SOCKS proxies in a row and silently bypasses the home computer.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"socks-bridge/internal/tor"
)

func main() {
	torAddr := flag.String("tor", "127.0.0.1:9050", "SOCKS port of the running Tor")
	address := flag.String("address", "", "onion address of Socks Bridge")
	url := flag.String("url", "https://api.ipify.org", "what to open")
	timeout := flag.Duration("timeout", 90*time.Second, "how long to wait for each response")
	flag.Parse()

	viaTor, err := proxy.SOCKS5("tcp", *torAddr, nil, proxy.Direct)
	if err != nil {
		fatal(err)
	}
	viaHome, err := proxy.SOCKS5("tcp", fmt.Sprintf("%s:%d", strings.TrimSpace(*address), tor.Port), nil, viaTor)
	if err != nil {
		fatal(err)
	}
	ok := true
	for _, route := range []struct {
		name   string
		dialer proxy.Dialer
	}{{"via home", viaHome}, {"via Tor", viaTor}} {
		text, err := get(route.dialer, *url, *timeout)
		if err != nil {
			text, ok = "ERROR "+err.Error(), false
		}
		fmt.Printf("%s: %s\n", route.name, text)
	}
	for _, target := range flag.Args() {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		conn, err := viaHome.(proxy.ContextDialer).DialContext(ctx, "tcp", target)
		cancel()
		if err != nil {
			fmt.Printf("%s closed: %v\n", target, err)
			continue
		}
		conn.Close()
		fmt.Printf("%s OPEN\n", target)
	}
	if !ok {
		os.Exit(1)
	}
}

func get(d proxy.Dialer, url string, timeout time.Duration) (string, error) {
	client := http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{DialContext: d.(proxy.ContextDialer).DialContext},
	}
	start := time.Now()
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	first := time.Since(start)
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	total := time.Since(start)
	if len(body) > 200 {
		return fmt.Sprintf("%s, %d bytes in %.1f s, response started after %.1f s", resp.Status, len(body), total.Seconds(), first.Seconds()), nil
	}
	return fmt.Sprintf("%s (%.1f s)", strings.TrimSpace(string(body)), total.Seconds()), nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "check:", err)
	os.Exit(1)
}
