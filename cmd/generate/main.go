// Command generate builds v1/<product>/latest.json for every product from the
// product repository's published GitHub releases and security advisories.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/open-wander/updates/generator"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Getenv("GITHUB_TOKEN"), os.Stdout, os.Stderr))
}

// run holds all the logic so tests inject the token and the API base instead
// of reading the environment. It returns 0 on success, 1 when any product
// failed and 2 on a usage error.
func run(ctx context.Context, args []string, token string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", ".", "directory that holds v1/")
	api := fs.String("api", defaultAPI, "GitHub API base URL (for tests)")
	var names []string
	fs.Func("product", "product to generate (repeatable, comma-separated); default all", func(v string) error {
		names = append(names, strings.Split(v, ",")...)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if len(names) == 0 {
		for name := range generator.Configs {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	for _, n := range names {
		if _, ok := generator.Configs[n]; !ok {
			fmt.Fprintf(stderr, "unknown product %q\n", n)
			return 2
		}
	}

	c, err := newClient(*api, token)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	failed := false
	for _, name := range names {
		if err := generateOne(ctx, c, *out, name, stdout); err != nil {
			failed = true
			fmt.Fprintf(stdout, "%s FAILED\n", name)
			for line := range strings.SplitSeq(err.Error(), "\n") {
				fmt.Fprintf(stderr, "%s: %s\n", name, line)
			}
		}
	}
	if failed {
		return 1
	}
	return 0
}

// generateOne writes nothing unless fetching and building both succeed
// without any error, so the last good file stays. A non-fatal Build error
// still yields a file; it is deliberately discarded.
func generateOne(ctx context.Context, c *client, out, name string, stdout io.Writer) error {
	repo := generator.Configs[name].Repo

	relPages, err := c.getPages(ctx, "/repos/"+repo+"/releases", nil)
	if err != nil {
		return err
	}
	var releases []generator.Release
	for _, p := range relPages {
		r, err := generator.DecodeReleases(p)
		if err != nil {
			return err
		}
		releases = append(releases, r...)
	}

	advPages, err := c.getPages(ctx, "/repos/"+repo+"/security-advisories", url.Values{"state": {"published"}})
	if err != nil {
		return err
	}
	var advisories []generator.RepoAdvisory
	for _, p := range advPages {
		a, err := generator.DecodeAdvisories(p)
		if err != nil {
			return err
		}
		advisories = append(advisories, a...)
	}

	f, err := generator.Build(name, releases, advisories)
	if err != nil {
		return err
	}
	data, err := generator.Marshal(f)
	if err != nil {
		return err
	}
	changed, err := writeIfChanged(out, name, data)
	if err != nil {
		return fmt.Errorf("writing product file failed: %w", err)
	}
	fmt.Fprintf(stdout, "%s latest=%s advisories=%d changed=%t\n", name, f.Latest, len(f.Advisories), changed)
	return nil
}
