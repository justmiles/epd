package daemon

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/render"
)

// store persists server state under the state directory:
//
//	screen.json        the current screen (metadata + frame id)
//	history.json       the history ring (metadata + frame ids)
//	frames/<id>.png    frames, content-addressed by SHA-256 of the PNG
//
// Every file is written atomically (temp file, fsync, rename, fsync dir), so
// a crash leaves either the old or the new version, plus at most a ".tmp-*"
// file that open removes. Frames are immutable and written before the JSON
// that references them, so committed JSON never points at a missing frame.
// Unreferenced frames are removed by gcFrames.
type store struct {
	dir           string
	noSync        bool // skip fsync (tests only): still atomic against process crashes, not power loss
	width, height int
}

const (
	screenFile  = "screen.json"
	historyFile = "history.json"
	framesDir   = "frames"
	tmpPrefix   = ".tmp-"
)

func openStore(dir string, width, height int, noSync bool) (*store, error) {
	s := &store{dir: dir, width: width, height: height, noSync: noSync}
	if err := os.MkdirAll(filepath.Join(dir, framesDir), 0o700); err != nil {
		return nil, err
	}
	// Remove debris from writes interrupted by a crash.
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), tmpPrefix) {
			return os.Remove(path)
		}
		return nil
	})
	return s, err
}

// writeAtomic replaces path with data so that readers (and a restart after
// a crash) see either the old or the new content, never a mix.
func (s *store) writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op after a successful rename
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := s.sync(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return s.sync(d)
}

func (s *store) writeJSON(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return s.writeAtomic(filepath.Join(s.dir, name), data)
}

// readJSON decodes name into v. It reports false if the file does not exist.
func (s *store) readJSON(name string, v any) (bool, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return true, nil
}

func (s *store) framePath(id string) string {
	return filepath.Join(s.dir, framesDir, id+".png")
}

// putFrame stores f as PNG and returns its id.
func (s *store) putFrame(f *panel.Frame) (string, error) {
	data, err := render.EncodePNG(f)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:16])
	if _, err := os.Stat(s.framePath(id)); err == nil {
		return id, nil
	}
	return id, s.writeAtomic(s.framePath(id), data)
}

// frame loads a stored frame.
func (s *store) frame(id string) (*panel.Frame, error) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return nil, fmt.Errorf("invalid frame id %q", id)
	}
	data, err := os.ReadFile(s.framePath(id))
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("frame %s: %w", id, err)
	}
	if b := img.Bounds(); b.Dx() != s.width || b.Dy() != s.height {
		return nil, fmt.Errorf("frame %s is %dx%d, panel is %dx%d", id, b.Dx(), b.Dy(), s.width, s.height)
	}
	return panel.FromImage(img, s.width, s.height), nil
}

// gcFrames removes stored frames whose ids are not in keep.
func (s *store) gcFrames(keep map[string]bool) error {
	entries, err := os.ReadDir(filepath.Join(s.dir, framesDir))
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".png")
		if !ok || keep[id] {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, framesDir, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *store) sync(f *os.File) error {
	if s.noSync {
		return nil
	}
	return f.Sync()
}
