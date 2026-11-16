package updater

import (
	"os"
	"path/filepath"
	"sort"
)

// KeepBackups is how many update backups (database snapshots in the data
// dir, old binaries next to the executable) are kept.
const KeepBackups = 3

// PruneBackups deletes all but the newest keep files matching glob.
// It returns the removed paths.
func PruneBackups(glob string, keep int) []string {
	files, _ := filepath.Glob(glob)
	type f struct {
		p string
		t int64
	}
	var list []f
	for _, p := range files {
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		list = append(list, f{p, fi.ModTime().UnixNano()})
	}
	if len(list) <= keep {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].t > list[j].t })
	var removed []string
	for _, x := range list[keep:] {
		if os.Remove(x.p) == nil {
			removed = append(removed, x.p)
		}
	}
	return removed
}

// DBBackupGlob matches the database snapshots taken before updates.
func DBBackupGlob(dataDir string) string { return filepath.Join(dataDir, "backup-before-*.db") }
