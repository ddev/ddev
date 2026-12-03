// Command upstream-check reports upstream releases that DDEV doesn't support or
// track yet, such as a new PostgreSQL major, a new PHP version, a new Node.js
// LTS, or a socktainer release newer than DDEV's minimum.
//
// With -create-issues it opens one GitHub issue per finding, labeled
// upstream-release, unless an issue with the same title exists in any state,
// so closing an issue stops it from being opened again.
// Run it from the repository root: go run ./cmd/upstream-check
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

func main() {
	createIssues := flag.Bool("create-issues", false, "open a GitHub issue for each finding that has none (needs gh and GH_TOKEN)")
	repo := flag.String("repo", "ddev/ddev", "repository to open issues in")
	flag.Parse()

	findings, errs := runChecks(newClient(), time.Now().UTC().Format(time.DateOnly))
	for _, f := range findings {
		fmt.Printf("%s\n%s\n\n", f.Title, f.Body)
	}
	fmt.Printf("%d finding(s)\n", len(findings))

	if *createIssues {
		if err := fileIssues(*repo, findings); err != nil {
			errs = append(errs, err)
		}
	}
	for _, err := range errs {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
	}
	if len(errs) > 0 {
		os.Exit(1)
	}
}
