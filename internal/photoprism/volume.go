package photoprism

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// Volume represents a drive or share mounted directly below the originals folder.
type Volume struct {
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
}

// VolumeDisconnected reports whether a file is in a top-level originals folder that is absent, unreadable or empty.
// Unmounting a drive leaves its mount point empty, so an empty folder counts as disconnected, too.
func VolumeDisconnected(originalsPath, fileRoot, fileName string) bool {
	if fileRoot != entity.RootOriginals && fileRoot != entity.RootUnknown {
		return false
	}

	top, _, nested := strings.Cut(fileName, "/")

	if !nested {
		return false
	}

	dir, err := os.Open(filepath.Join(originalsPath, top)) //nolint:gosec // G304: path is based on an indexed file name.

	if err != nil {
		return true
	}

	defer dir.Close()

	_, err = dir.Readdirnames(1)

	return err != nil
}

// FlagMissing flags a file as missing, unless it is on a disconnected volume.
func FlagMissing(f *entity.File) error {
	if VolumeDisconnected(Config().OriginalsPath(), f.FileRoot, f.FileName) {
		return nil
	}

	return f.Update("FileMissing", true)
}

// Volumes returns the volumes mounted directly below originals, and the disconnected ones with indexed files.
func Volumes(originalsPath string) ([]Volume, error) {
	mounts, err := fs.MountPoints(originalsPath)

	if err != nil {
		log.Debugf("volumes: %s (find mount points)", clean.Error(err))
	}

	return volumesFrom(originalsPath, mounts)
}

// volumesFrom returns the volumes for the specified mount points, sorted by name.
func volumesFrom(originalsPath string, mounts []string) (volumes []Volume, err error) {
	ignore := fs.NewIgnoreList(fs.PPIgnoreFilename, true, false)
	_ = ignore.Path(originalsPath)

	// skip reports whether the indexer skips the top-level folder with the specified name.
	skip := func(name string) bool {
		return ignore.Ignore(filepath.Join(originalsPath, name)) || fs.InStorageFolder(originalsPath, name)
	}

	for _, mount := range mounts {
		name := fs.RelName(mount, originalsPath)

		if strings.Contains(name, "/") || skip(name) || VolumeDisconnected(originalsPath, entity.RootOriginals, name+"/") {
			continue
		}

		volumes = append(volumes, Volume{Name: name, Connected: true})
	}

	folders, err := query.FoldersByRoot(entity.RootOriginals, false)

	if err != nil {
		return volumes, err
	}

	checked := make(map[string]bool)

	for _, folder := range folders {
		name, _, _ := strings.Cut(folder.Path, "/")

		if name == "" || checked[name] {
			continue
		}

		checked[name] = true

		if skip(name) || !VolumeDisconnected(originalsPath, entity.RootOriginals, name+"/") {
			continue
		} else if found, findErr := query.HasOriginals(name); findErr != nil {
			return volumes, findErr
		} else if found {
			volumes = append(volumes, Volume{Name: name})
		}
	}

	slices.SortFunc(volumes, func(a, b Volume) int { return cmp.Compare(a.Name, b.Name) })

	return volumes, nil
}
