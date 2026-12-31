//go:build windows

package main

import _ "embed"

// build.sh puts the files here.
var (
	//go:embed payload/bridges.txt
	embeddedBridges string
	//go:embed payload/bridges.key
	bridgeListKeys string
	//go:embed payload/client.pub
	clientPublicKey string
)
