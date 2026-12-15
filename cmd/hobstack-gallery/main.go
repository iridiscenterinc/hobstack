// Command hobstack-gallery builds the community gallery's index.json from the GitHub repos tagged
// with the topic hobstack-mod. It runs in the gallery repo's Action (scripts/gallery/index.yml).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"hobstack/internal/gallery"
)

func main() {
	out := flag.String("out", "index.json", "where to write the index")
	flag.Parse()

	b := &gallery.Builder{
		APIURL: "https://api.github.com",
		RawURL: "https://raw.githubusercontent.com",
		Token:  os.Getenv("GITHUB_TOKEN"),
		HTTP:   &http.Client{Timeout: 30 * time.Second},
		Log:    log.Printf,
	}
	var old gallery.Index
	haveOld := false
	if data, err := os.ReadFile(*out); err == nil && json.Unmarshal(data, &old) == nil {
		haveOld = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	idx, err := b.Build(ctx)
	if err != nil {
		// Exit with an error: the Action fails and the old index.json stays as it was.
		log.Fatalf("build: %v", err)
	}

	// Write only when the mods changed (or there is no file yet), so the Action has nothing to commit otherwise.
	if haveOld && !gallery.IndexChanged(old, idx) {
		fmt.Printf("%d mods, unchanged\n", len(idx.Mods))
		return
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d mods, written to %s\n", len(idx.Mods), *out)
}
