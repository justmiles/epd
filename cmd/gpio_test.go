package cmd

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Only `epd serve` may touch the panel hardware: no other command file
// imports the GPIO driver.
func TestOnlyServeImportsHardware(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	hardware := []string{"github.com/justmiles/epd/lib/epd7in5v2", "github.com/stianeikeland/go-rpio"}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "serve.go" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			for _, hw := range hardware {
				if strings.HasPrefix(path, hw) {
					t.Errorf("%s imports %s; only serve.go may open the panel", f, path)
				}
			}
		}
	}
}

// Client commands run without --device: building the tree never opens GPIO
// and the server flags live on serve only.
func TestDeviceFlagIsServeOnly(t *testing.T) {
	root := newRootCmd()
	if root.PersistentFlags().Lookup("device") != nil {
		t.Fatal("--device must not be a global flag")
	}
	serve, _, err := root.Find([]string{"serve"})
	if err != nil || serve.Flags().Lookup("device") == nil {
		t.Fatalf("serve should keep --device (%v)", err)
	}
}
