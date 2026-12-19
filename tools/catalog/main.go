// Command catalog verifies an offline publisher feed using the panel's policy.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/integrations"
)

func main() {
	dir := flag.String("dir", "", "directory containing the signed feed and ZIPs")
	key := flag.String("key", "", "trusted publisher Ed25519 public key in PEM format")
	flag.Parse()
	if *dir == "" || *key == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	feed, err := integrations.VerifyCatalog(*dir, *key, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Verified %s through %s\n", feed.Publisher, feed.Expires.UTC().Format(time.RFC3339))
	for _, item := range feed.Packages {
		fmt.Printf("%s %s %s %d bytes SHA-256 %s\n", item.ID, item.Name, item.Version, item.Size(), item.Digest)
	}
}
