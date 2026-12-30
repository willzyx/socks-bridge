// keygen creates the client key and produces the file for whoever connects.
//
//	keygen -dir secrets                    create a pair if there is none yet
//	keygen -dir secrets -address X.onion   print the contents of X.auth_private
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"socks-bridge/internal/clientauth"
)

func main() {
	dir := flag.String("dir", "secrets", "folder with the client key")
	address := flag.String("address", "", "onion address that needs an .auth_private file")
	flag.Parse()

	var err error
	if *address == "" {
		err = create(*dir)
	} else {
		err = printClient(*dir, *address)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "keygen:", err)
		os.Exit(1)
	}
}

func create(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	privatePath := filepath.Join(dir, "client.key")
	if _, err := os.Lstat(privatePath); err == nil {
		return fmt.Errorf("%s already exists, not creating a new key: installed copies only accept the old one", privatePath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	private, public, err := clientauth.Generate()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "client.pub"), []byte(public+"\n"), 0o600); err != nil {
		return err
	}
	return os.WriteFile(privatePath, []byte(private+"\n"), 0o600)
}

func printClient(dir, address string) error {
	private, err := os.ReadFile(filepath.Join(dir, "client.key"))
	if err != nil {
		return err
	}
	line, err := clientauth.ClientLine(address, string(private))
	if err != nil {
		return err
	}
	_, err = fmt.Print(line)
	return err
}
