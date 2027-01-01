package remotehost

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/localfile"
)

// Only requested after confirmation and when the user opted into SSH
// Timeline. Match the desktop's per-deletion budget in one round trip.
func TrashBackup(root string, q Request) (map[string][]byte, error) {
	if q.InputSize < 1 || q.InputSize > 32<<20 || q.Revision == "" {
		return nil, os.ErrInvalid
	}
	q.Op = "trash-review"
	if rev, e := Entry(root, q); e != nil || rev != q.Revision {
		return nil, os.ErrInvalid
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	files := map[string][]byte{}
	remaining := 32 << 20
	err = fs.WalkDir(dir.FS(), q.Target, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.EqualFold(d.Name(), ".git") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		name, e := nativeName(path)
		if e != nil {
			return nil
		}
		for _, pattern := range q.Args {
			if ok, _ := filepath.Match(pattern, d.Name()); ok {
				return nil
			}
			if ok, _ := filepath.Match(filepath.FromSlash(pattern), name); ok {
				return nil
			}
		}
		b, e := localfile.Read(dir, name, int64(min(remaining, q.InputSize)))
		if e == nil {
			files[path] = b
			remaining -= len(b)
			if len(files) == 1000 || remaining == 0 {
				return fs.SkipAll
			}
		}
		return nil
	})
	return files, err
}
