// Command webdist copies the SvelteKit build (web/build) into internal/webui/dist for embedding,
// excluding the dev/ folder (contracts/api.md 1.1). Run from the repo root after `npm run build`:
//
//	go run ./cmd/webdist && go build -o bin/linka ./cmd/linka
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	src := flag.String("src", "web/build", "web build directory")
	dst := flag.String("dst", "internal/webui/dist", "embed directory")
	flag.Parse()
	if err := run(*src, *dst); err != nil {
		fmt.Fprintln(os.Stderr, "webdist:", err)
		os.Exit(1)
	}
}

func run(src, dst string) error {
	if _, err := os.Stat(filepath.Join(src, "index.html")); err != nil {
		return fmt.Errorf("no web build in %s (run npm run build in web/): %w", src, err)
	}
	entries, err := os.ReadDir(dst)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range entries {
		if e.Name() == ".keep" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	n := 0
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == "." {
			return nil
		}
		if rel == "dev" || strings.HasPrefix(rel, "dev"+string(filepath.Separator)) {
			return fs.SkipDir
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		n++
		return copyFile(p, out)
	})
	if err != nil {
		return err
	}
	fmt.Printf("webdist: %d files → %s\n", n, dst)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
