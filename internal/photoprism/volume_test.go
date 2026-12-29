package photoprism

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newVolumeTestFile indexes a file with the specified name in originals, without creating it on disk.
func newVolumeTestFile(t *testing.T, name string) *entity.File {
	t.Helper()

	photo := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: filepath.Dir(name), PhotoName: rnd.Base36(8), PhotoQuality: 3}
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: name, FileRoot: entity.RootOriginals, FileHash: testHash(), FileType: "jpg", FilePrimary: true}
	require.NoError(t, file.Create())

	return file
}

// volumeTestFileMissing reports whether the stored file is flagged as missing.
func volumeTestFileMissing(t *testing.T, id uint) bool {
	t.Helper()

	var file entity.File
	require.NoError(t, entity.UnscopedDb().First(&file, "id = ?", id).Error)

	return file.FileMissing
}

func TestVolumeDisconnected(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "empty"), fs.ModeDir))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "usb"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "usb", "a.jpg"), []byte("a"), fs.ModeFile))
	require.NoError(t, os.WriteFile(filepath.Join(root, "file"), []byte("a"), fs.ModeFile))
	require.NoError(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, "broken")))
	require.NoError(t, os.Symlink(filepath.Join(root, "usb"), filepath.Join(root, "linked")))

	tests := []struct {
		name, fileRoot, fileName string
		want                     bool
	}{
		{"Absent", entity.RootOriginals, "absent/a.jpg", true},
		{"AbsentSubfolder", entity.RootOriginals, "absent/2020/a.jpg", true},
		{"UnknownRoot", entity.RootUnknown, "absent/a.jpg", true},
		{"Empty", entity.RootOriginals, "empty/a.jpg", true},
		{"EmptyFolderName", entity.RootOriginals, "empty/", true},
		{"BrokenLink", entity.RootOriginals, "broken/a.jpg", true},
		{"NotListable", entity.RootOriginals, "file/a.jpg", true},
		{"Linked", entity.RootOriginals, "linked/b.jpg", false},
		{"Connected", entity.RootOriginals, "usb/b.jpg", false},
		{"DeletedSubfolder", entity.RootOriginals, "usb/2020/b.jpg", false},
		{"RootFile", entity.RootOriginals, "b.jpg", false},
		{"Sidecar", entity.RootSidecar, "absent/a.jpg", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, VolumeDisconnected(root, tt.fileRoot, tt.fileName))
		})
	}
}

func TestFlagMissing(t *testing.T) {
	dir := "volume-" + rnd.Base36(8)
	root := filepath.Join(Config().OriginalsPath(), dir)
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	file := newVolumeTestFile(t, dir+"/a.jpg")

	t.Run("Disconnected", func(t *testing.T) {
		require.NoError(t, FlagMissing(file))
		assert.False(t, volumeTestFileMissing(t, file.ID))
	})
	t.Run("Deleted", func(t *testing.T) {
		require.NoError(t, os.MkdirAll(root, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(root, "b.jpg"), []byte("b"), fs.ModeFile))
		require.NoError(t, FlagMissing(file))
		assert.True(t, volumeTestFileMissing(t, file.ID))
	})
}

func TestVolumes(t *testing.T) {
	dir := "volume-" + rnd.Base36(8)
	folder := entity.NewFolder(entity.RootOriginals, dir, entity.Now())
	require.NoError(t, folder.Create())
	t.Cleanup(func() { entity.UnscopedDb().Delete(&folder) })
	newVolumeTestFile(t, dir+"/a.jpg")

	volumes, err := Volumes(Config().OriginalsPath())
	require.NoError(t, err)
	assert.Contains(t, volumes, Volume{Name: dir})
}

func TestVolumesFrom(t *testing.T) {
	root := t.TempDir()
	prefix := "volume-" + rnd.Base36(8)

	for _, name := range []string{"usb", "usb/nested", "storage", "ignored", ".hidden", "empty"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, name), fs.ModeDir))
		if name != "empty" {
			require.NoError(t, os.WriteFile(filepath.Join(root, name, "a.jpg"), []byte("a"), fs.ModeFile))
		}
	}

	require.NoError(t, os.WriteFile(filepath.Join(root, "storage", fs.PPStorageFilename), nil, fs.ModeFile))
	require.NoError(t, os.WriteFile(filepath.Join(root, fs.PPIgnoreFilename), []byte("ignored\n"), fs.ModeFile))

	mounts := []string{}

	for _, name := range []string{"usb", "usb/nested", "storage", "ignored", ".hidden", "empty"} {
		mounts = append(mounts, filepath.Join(root, name))
	}

	// The top-level folder of the first volume has no row of its own, and the second has no files.
	for _, name := range []string{prefix + "-gone/2020", prefix + "-unused"} {
		folder := entity.NewFolder(entity.RootOriginals, name, entity.Now())
		require.NoError(t, folder.Create())
		t.Cleanup(func() { entity.UnscopedDb().Delete(&folder) })
	}

	newVolumeTestFile(t, prefix+"-gone/2020/a.jpg")

	volumes, err := volumesFrom(root, mounts)
	require.NoError(t, err)
	assert.Contains(t, volumes, Volume{Name: "usb", Connected: true})
	assert.Contains(t, volumes, Volume{Name: prefix + "-gone"})
	assert.NotContains(t, volumes, Volume{Name: prefix + "-unused"})

	connected := 0

	for _, v := range volumes {
		if v.Connected {
			connected++
		}
	}

	assert.Equal(t, 1, connected)
}

// TestPurge_Start_Disconnected checks that a purge keeps the files and duplicates on a disconnected volume.
func TestPurge_Start_Disconnected(t *testing.T) {
	cfg := config.NewMinimalTestConfigWithDb("purge-volume", t.TempDir())
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	dir := "purge-" + rnd.Base36(8)
	root := filepath.Join(cfg.OriginalsPath(), dir)
	other := filepath.Join(cfg.OriginalsPath(), "other")
	require.NoError(t, os.MkdirAll(other, fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(other, "keep.txt"), []byte("keep"), fs.ModeFile))

	file := newVolumeTestFile(t, dir+"/a.jpg")
	require.NoError(t, entity.AddDuplicate(dir+"/b.jpg", entity.RootOriginals, file.FileHash, 100, 1))

	// purge runs a purge of all originals and returns the number of files flagged below the volume.
	purge := func(dry bool) (flagged int) {
		files, _, _, err := NewPurge(cfg, NewFiles()).Start(PurgeOptions{Dry: dry, Force: true})
		require.NoError(t, err)
		for name := range files {
			if fs.InDir(name, root) {
				flagged++
			}
		}
		return flagged
	}

	t.Run("Absent", func(t *testing.T) {
		assert.Zero(t, purge(true))
		assert.Zero(t, purge(false))
		assert.False(t, volumeTestFileMissing(t, file.ID))
	})
	t.Run("Empty", func(t *testing.T) {
		require.NoError(t, os.MkdirAll(root, fs.ModeDir))
		assert.Zero(t, purge(false))
		assert.False(t, volumeTestFileMissing(t, file.ID))
	})
	t.Run("Reconnected", func(t *testing.T) {
		require.NoError(t, os.WriteFile(filepath.Join(root, "a.jpg"), []byte("a"), fs.ModeFile))
		require.NoError(t, os.WriteFile(filepath.Join(root, "b.jpg"), []byte("a"), fs.ModeFile))
		assert.Zero(t, purge(false))
	})
	t.Run("Deleted", func(t *testing.T) {
		require.NoError(t, os.Rename(filepath.Join(root, "a.jpg"), filepath.Join(root, "c.jpg")))
		require.NoError(t, os.Remove(filepath.Join(root, "b.jpg")))
		assert.Equal(t, 2, purge(false))
		assert.True(t, volumeTestFileMissing(t, file.ID))
	})
}

// TestIndex_MediaFile_Disconnected checks that a copy does not replace the entry of a file on a disconnected volume.
func TestIndex_MediaFile_Disconnected(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	useTestDb(t, "index-volume")
	cfg := config.NewMinimalTestConfigWithDb("index-volume", filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
	root := filepath.Join(cfg.OriginalsPath(), "usb")
	original := filepath.Join(root, "volume.jpg")
	require.NoError(t, os.MkdirAll(root, fs.ModeDir))
	writeStatementsJpeg(t, original, "volume")

	// index indexes a file and returns the status and the name the index has for its content.
	index := func(name string) (IndexStatus, string) {
		mf, err := NewMediaFile(name)
		require.NoError(t, err)
		res := ind.MediaFile(mf, IndexOptionsSingle(cfg), "", "")
		require.NoError(t, res.Err)
		var file entity.File
		require.NoError(t, entity.UnscopedDb().First(&file, "file_hash = ?", mf.Hash()).Error)
		return res.Status, file.FileName
	}

	status, _ := index(original)
	require.Equal(t, IndexAdded, status)

	// A copy is a duplicate while the volume is not connected.
	copied := filepath.Join(cfg.OriginalsPath(), "other", "copy.jpg")
	require.NoError(t, fs.Copy(original, copied, false))
	require.NoError(t, os.RemoveAll(root))
	status, name := index(copied)
	assert.Equal(t, IndexDuplicate, status)
	assert.Equal(t, "usb/volume.jpg", name)

	// It replaces the original once that is gone from a connected volume.
	require.NoError(t, os.MkdirAll(root, fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "keep.txt"), []byte("keep"), fs.ModeFile))
	_, name = index(copied)
	assert.Equal(t, "other/copy.jpg", name)
}
