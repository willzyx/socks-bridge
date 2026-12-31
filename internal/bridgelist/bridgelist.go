// Package bridgelist gets new bridges. While there is a connection, the program finds them itself, see Fresh. If that
// has not helped, it takes the ones that the owner publishes for the installed programs, see Updater.
//
// The owner's file lies in the open, so it is encrypted: published bridges get blocked quickly. And it is signed:
// the program takes bridges only from the owner. Both keys are derived from the client key.
package bridgelist

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"socks-bridge/internal/clientauth"
	"socks-bridge/internal/tor"
)

// The installed programs know the keys derived with these labels, so the labels must never change.
const (
	signLabel    = "socks-bridge bridge list signature v1"
	encryptLabel = "socks-bridge bridge list encryption v1"
)

const encryptKeySize = 32 // AES-256

// List is a list of bridges from any source.
type List struct {
	Date    time.Time // when the list was made. Zero if unknown
	Bridges []string
}

// Merge puts the lists together, the newest first. The order matters when the same bridge is in several lists with
// different parameters: only the first line is used. This is common with Snowflake, whose bridges are always the same.
func Merge(lists ...List) ([]string, error) {
	lists = slices.Clone(lists)
	slices.SortStableFunc(lists, func(a, b List) int { return b.Date.Compare(a.Date) })
	var all []string
	for _, list := range lists {
		all = append(all, list.Bridges...)
	}
	return tor.ParseBridges(strings.Join(all, "\n"))
}

// A list that is not from the owner is a text file: a line with the date and the bridges, one per line.
const datePrefix = "# "

// maxAhead is how far in the future a date may be: the clock of this computer may be a little slow.
const maxAhead = 24 * time.Hour

func (l List) text() string {
	return datePrefix + l.Date.UTC().Format(time.RFC3339) + "\n" + strings.Join(l.Bridges, "\n") + "\n"
}

// Parse reads a list that is not from the owner. The date may be missing. A date in the future means that the clock
// was wrong then or is wrong now, so it says nothing.
func Parse(text string, now time.Time) (List, error) {
	var list List
	var err error
	if list.Bridges, err = tor.ParseBridges(text); err != nil {
		// The error quotes the bridge, and bridges must not get into the log.
		return List{}, errors.New("the list of bridges is empty or damaged")
	}
	first, _, _ := strings.Cut(text, "\n")
	if date, ok := strings.CutPrefix(strings.TrimSpace(first), datePrefix); ok {
		if d, err := time.Parse(time.RFC3339, date); err == nil && !d.After(now.Add(maxAhead)) {
			list.Date = d
		}
	}
	return list, nil
}

// Keys returns what the program needs to open the files. It is not enough to create them.
func Keys(clientPrivate string) (string, error) {
	sign, encrypt, err := derive(clientPrivate)
	if err != nil {
		return "", err
	}
	public := sign.Public().(ed25519.PublicKey)
	return base64.StdEncoding.EncodeToString(append(public[:len(public):len(public)], encrypt...)), nil
}

func derive(clientPrivate string) (sign ed25519.PrivateKey, encrypt []byte, err error) {
	seed, err := clientauth.Derive(clientPrivate, signLabel, ed25519.SeedSize)
	if err != nil {
		return nil, nil, err
	}
	encrypt, err = clientauth.Derive(clientPrivate, encryptLabel, encryptKeySize)
	return ed25519.NewKeyFromSeed(seed), encrypt, err
}

// Seal turns a list of bridges, one per line, into a file for publishing.
func Seal(clientPrivate, bridges string, date time.Time) (string, List, error) {
	sign, encrypt, err := derive(clientPrivate)
	if err != nil {
		return "", List{}, err
	}
	// Better to find out about a mistake here than from the log of a computer that cannot be reached.
	list := List{Date: date.UTC().Truncate(time.Second)}
	if list.Bridges, err = tor.ParseBridges(bridges); err != nil {
		return "", List{}, err
	}
	aead, err := newAEAD(encrypt)
	if err != nil {
		return "", List{}, err
	}
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	text := list.Date.Format(time.RFC3339) + "\n" + strings.Join(list.Bridges, "\n") + "\n"
	box := aead.Seal(nonce, nonce, []byte(text), nil)
	return base64.StdEncoding.EncodeToString(append(ed25519.Sign(sign, box), box...)) + "\n", list, nil
}

// Open checks the signature and reads the list. The keys come from Keys.
func Open(keys, file string) (List, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(keys))
	if err != nil || len(k) != ed25519.PublicKeySize+encryptKeySize {
		return List{}, errors.New("invalid keys of the bridge list")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(file))
	if err != nil || len(data) < ed25519.SignatureSize {
		return List{}, errors.New("this is not a bridge list")
	}
	signature, box := data[:ed25519.SignatureSize], data[ed25519.SignatureSize:]
	if !ed25519.Verify(k[:ed25519.PublicKeySize], box, signature) {
		return List{}, errors.New("the signature is not the owner's")
	}
	aead, err := newAEAD(k[ed25519.PublicKeySize:])
	if err != nil {
		return List{}, err
	}
	if len(box) < aead.NonceSize() {
		return List{}, errors.New("the bridge list is cut short")
	}
	text, err := aead.Open(nil, box[:aead.NonceSize()], box[aead.NonceSize():], nil)
	if err != nil {
		return List{}, fmt.Errorf("the bridge list cannot be decrypted: %w", err)
	}
	date, bridges, _ := strings.Cut(string(text), "\n")
	var list List
	if list.Date, err = time.Parse(time.RFC3339, date); err != nil {
		return List{}, errors.New("the bridge list has no date")
	}
	if list.Bridges, err = tor.ParseBridges(bridges); err != nil {
		// The error quotes the bridge, and bridges must not get into the log. Seal does not let mistakes
		// through, so the list must be meant for a newer version.
		return List{}, errors.New("this version does not understand the bridges in the list")
	}
	return list, nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
