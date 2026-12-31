//go:build windows

package main

import _ "embed"

// build.sh puts the files here. Only what stays the same from build to build belongs in the program: to antivirus
// programs every new exe is an unknown file. That is why the bridges are installed as a separate file.
var (
	//go:embed payload/bridges.key
	bridgeListKeys string
	//go:embed payload/client.pub
	clientPublicKey string
)
