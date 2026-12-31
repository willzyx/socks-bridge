// seal signs and encrypts a list of bridges for the installed programs. publish.sh publishes the result.
//
//	seal -dir secrets < list.txt   print the file for publishing
//	seal -dir secrets -keys        print the keys that build.sh embeds in the program
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"socks-bridge/internal/bridgelist"
)

func main() {
	dir := flag.String("dir", "secrets", "folder with the client key")
	keys := flag.Bool("keys", false, "print the keys for the program")
	flag.Parse()

	if err := run(*dir, *keys); err != nil {
		fmt.Fprintln(os.Stderr, "seal:", err)
		os.Exit(1)
	}
}

func run(dir string, keys bool) error {
	private, err := os.ReadFile(filepath.Join(dir, "client.key"))
	if err != nil {
		return err
	}
	if keys {
		out, err := bridgelist.Keys(string(private))
		if err != nil {
			return err
		}
		fmt.Println(out)
		return nil
	}
	bridges, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	file, list, err := bridgelist.Seal(string(private), string(bridges), time.Now())
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "sealed %d bridges, %s\n", len(list.Bridges), list.Date.Format(time.RFC3339))
	fmt.Print(file)
	return nil
}
