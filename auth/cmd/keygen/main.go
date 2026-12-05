package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"log"
)

func main() {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("JWT_PRIVATE_KEY=%s\nJWT_PUBLIC_KEY=%s\n",
		base64.StdEncoding.EncodeToString(private.Seed()), base64.StdEncoding.EncodeToString(public))
}
