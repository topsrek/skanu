// Package demodata loads the sample scans from the filesystem.
// The JPEGs are not compiled into the binary and are not part of the git tree.
package demodata

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Sample is one demo image on disk.
type Sample struct {
	File         string
	ExpectedType string
	Data         []byte
}

// LoadSamples reads every JPEG and PNG from the first samples directory it
// finds. The search order is SKANU_SAMPLES_DIR, /data/samples,
// ./app/demodata/samples, ./demodata/samples, then ./app/testdata.
func LoadSamples() ([]Sample, error) {
	dir := findSamplesDir()
	if dir == "" {
		return nil, fmt.Errorf("kein Ordner mit Demobildern")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !isImageName(e.Name()) {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	out := make([]Sample, 0, len(names))
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(data) == 0 {
			continue
		}
		out = append(out, Sample{File: name, ExpectedType: guessType(name), Data: data})
	}
	return out, nil
}

func findSamplesDir() string {
	if d := strings.TrimSpace(os.Getenv("SKANU_SAMPLES_DIR")); d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	if dirHasImages("/data/samples") {
		return "/data/samples"
	}
	rel := []string{
		filepath.Join("app", "demodata", "samples"),
		filepath.Join("demodata", "samples"),
		filepath.Join("app", "testdata"),
	}
	for _, root := range searchRoots() {
		for _, r := range rel {
			p := filepath.Join(root, r)
			if dirHasImages(p) {
				return p
			}
		}
	}
	return ""
}

func searchRoots() []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	if cwd, err := os.Getwd(); err == nil {
		dir := cwd
		for i := 0; i < 6; i++ {
			add(dir)
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if exe, err := os.Executable(); err == nil {
		add(filepath.Dir(exe))
	}
	return out
}

func dirHasImages(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && isImageName(e.Name()) {
			return true
		}
	}
	return false
}

func isImageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png":
		return true
	default:
		return false
	}
}

func guessType(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "rechnung"):
		return "rechnung"
	case strings.Contains(n, "kassenbon"):
		return "kassenbon"
	case strings.Contains(n, "brief"):
		return "brief"
	default:
		return "sonstiges"
	}
}
