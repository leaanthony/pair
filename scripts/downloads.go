//go:build ignore

// downloads puts a release into the documentation: its version, its date, and the size of
// each of its files. Run it when the release has all its files, those of PAIR Studio too:
//
//	go run scripts/downloads.go v1.3.0
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// These pages name the release or its files.
var pages = []string{"docs/downloads.md", "docs/reference-implementation.md", "static/studio/index.html"}

var (
	pinned = regexp.MustCompile(`(releases/(?:tag|download)/|github\.com/leaanthony/pair(?:/cmd/pair)?@)v\d+\.\d+\.\d+`)
	named  = regexp.MustCompile(`(release is \*\*|Version )v?\d+\.\d+\.\d+`)
	dated  = regexp.MustCompile(`\b\d{1,2} (?:January|February|March|April|May|June|July|August|September|October|November|December) \d{4}\b`)
	link   = regexp.MustCompile(`releases/(?:latest/download|download/v[\d.]+)/([\w.-]+)`)
	size   = regexp.MustCompile(`\b\d+\.\d&nbsp;[KM]B\b`)
)

type release struct {
	Tag       string    `json:"tag_name"`
	Published time.Time `json:"published_at"`
	Assets    []struct {
		Name string
		Size int
	}
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 || !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).MatchString(os.Args[1]) {
		log.Fatal("usage: go run scripts/downloads.go v1.2.3")
	}
	r, err := fetch(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	done := make([]string, len(pages))
	for i, page := range pages { // all of them first, so that nothing is written if one is wrong
		text, err := os.ReadFile(page)
		if err == nil {
			done[i], err = update(string(text), r)
		}
		if err != nil {
			log.Fatalf("%s: %v", page, err)
		}
	}
	links := link.FindAllStringSubmatch(strings.Join(done, "\n"), -1)
	for _, a := range r.Assets {
		if !slices.ContainsFunc(links, func(l []string) bool { return l[1] == a.Name }) {
			log.Fatalf("no page has a link to %s", a.Name)
		}
	}
	for i, page := range pages {
		if err := os.WriteFile(page, []byte(done[i]), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("The documentation has", r.Tag, "of", r.Published.Format("2 January 2006"))
}

func fetch(tag string) (r release, err error) {
	resp, err := http.Get("https://api.github.com/repos/leaanthony/pair/releases/tags/" + tag)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return r, fmt.Errorf("release %s: %s", tag, resp.Status)
	}
	return r, json.NewDecoder(resp.Body).Decode(&r)
}

func update(text string, r release) (string, error) {
	sizes := map[string]int{}
	for _, a := range r.Assets {
		sizes[a.Name] = a.Size
	}
	text = pinned.ReplaceAllString(text, "${1}"+r.Tag)
	text = named.ReplaceAllStringFunc(text, func(was string) string {
		start := named.FindStringSubmatch(was)[1]
		if strings.HasPrefix(was[len(start):], "v") {
			return start + r.Tag
		}
		return start + r.Tag[1:]
	})
	text = dated.ReplaceAllString(text, r.Published.Format("2 January 2006"))

	// The size of a file comes after its link, and before the next one.
	var out strings.Builder
	links := link.FindAllStringSubmatchIndex(text, -1)
	at := 0
	for i, l := range links {
		name, end := text[l[2]:l[3]], len(text)
		if i+1 < len(links) {
			end = links[i+1][0]
		}
		bytes, ok := sizes[name]
		if !ok {
			return "", fmt.Errorf("%s has no file %s", r.Tag, name)
		}
		if strings.HasSuffix(name, "SHA256SUMS") {
			continue
		}
		s := size.FindStringIndex(text[l[1]:end])
		if s == nil {
			return "", errors.New("there is no size after the link to " + name)
		}
		out.WriteString(text[at : l[1]+s[0]])
		out.WriteString(show(bytes))
		at = l[1] + s[1]
	}
	out.WriteString(text[at:])
	return out.String(), nil
}

// show is a size as the documentation has it: 1 KB is 1,000 bytes.
func show(bytes int) string {
	if bytes < 999_950 {
		return fmt.Sprintf("%.1f&nbsp;KB", float64(bytes)/1e3)
	}
	return fmt.Sprintf("%.1f&nbsp;MB", float64(bytes)/1e6)
}
