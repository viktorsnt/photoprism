package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestDownloadName(t *testing.T) {
	t.Run("File", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "api/v1/dl?name=file", nil)
		assert.NoError(t, err)

		c := &gin.Context{
			Request: req,
		}

		assert.Equal(t, customize.DownloadNameFile, DownloadName(c))
	})
	t.Run("Share", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "api/v1/dl?name=share", nil)
		assert.NoError(t, err)

		c := &gin.Context{
			Request: req,
		}

		assert.Equal(t, customize.DownloadNameShare, DownloadName(c))
	})
	t.Run("Original", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodGet, "api/v1/dl?name=original", nil)
		assert.NoError(t, err)

		c := &gin.Context{
			Request: req,
		}

		assert.Equal(t, customize.DownloadNameOriginal, DownloadName(c))
	})
}

func TestGetDownload(t *testing.T) {
	t.Run("NotFound", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetDownload(router)
		r := PerformRequest(app, "GET", "/api/v1/dl/123xxx?t="+conf.DownloadToken())
		// An unknown hash returns the same SVG 404 as a hidden/missing one (no existence disclosure).
		assert.Equal(t, http.StatusNotFound, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
	})
	t.Run("MissingOriginal", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetDownload(router)
		r := PerformRequest(app, "GET", "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818?t="+conf.DownloadToken())
		// Same status and body type as the unknown-hash case above — the two are indistinguishable.
		assert.Equal(t, http.StatusNotFound, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
	})
	t.Run("InvalidDownloadToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		GetDownload(router)
		r := PerformRequest(app, "GET", "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818?t=xxx")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
}

// TestGetDownload_Missing checks that only a file on a connected volume is flagged as missing.
func TestGetDownload_Missing(t *testing.T) {
	app, router, conf := NewApiTest()
	GetDownload(router)

	dir := "volume-" + rnd.Base36(8)
	root := filepath.Join(conf.OriginalsPath(), dir)
	hash := strings.Repeat("0", 32) + rnd.Base36(8)
	photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoQuality: 3}
	require.NoError(t, photo.Create())
	file := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: dir + "/a.jpg", FileRoot: entity.RootOriginals, FileHash: hash, FileType: "jpg", FilePrimary: true}
	require.NoError(t, file.Create())
	t.Cleanup(func() {
		_, _ = photo.DeletePermanently()
		_ = os.RemoveAll(root)
	})

	// missing requests the file and reports whether it is flagged as missing afterwards.
	missing := func() bool {
		r := PerformRequest(app, http.MethodGet, "/api/v1/dl/"+hash+"?t="+conf.DownloadToken())
		require.Equal(t, http.StatusNotFound, r.Code)
		var f entity.File
		require.NoError(t, entity.UnscopedDb().First(&f, "id = ?", file.ID).Error)
		return f.FileMissing
	}

	assert.False(t, missing(), "disconnected")
	require.NoError(t, os.MkdirAll(root, fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "b.jpg"), []byte("b"), fs.ModeFile))
	assert.True(t, missing(), "deleted")
}
