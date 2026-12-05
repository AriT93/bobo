package docs

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// maxIDFiles bounds the .org files scanned for id: links per directory.
const maxIDFiles = 5000

var homeDir = os.UserHomeDir

// idIndex maps Org :ID: properties to files, per scanned directory. An
// index is built once per directory and kept for the process lifetime.
type idIndex struct {
	mu   sync.Mutex
	dirs map[string]map[string]string
}

var ids = &idIndex{dirs: map[string]map[string]string{}}

var idProp = regexp.MustCompile(`^\s*:ID:\s+(\S+)\s*$`)

func (x *idIndex) lookup(dir, id string) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	m, ok := x.dirs[dir]
	if !ok {
		m = scanIDs(dir)
		x.dirs[dir] = m
	}
	return m[strings.ToLower(id)]
}

// scanIDs reads up to maxIDFiles .org files under dir, skipping hidden
// directories, and returns lower-case ID -> absolute path. The first file
// with an ID wins.
func scanIDs(dir string) map[string]string {
	m := map[string]string{}
	n := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".org") || !d.Type().IsRegular() {
			return nil
		}
		if n++; n > maxIDFiles {
			return filepath.SkipAll
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if mm := idProp.FindStringSubmatch(sc.Text()); mm != nil {
				if _, dup := m[strings.ToLower(mm[1])]; !dup {
					m[strings.ToLower(mm[1])] = p
				}
			}
		}
		return nil
	})
	return m
}
