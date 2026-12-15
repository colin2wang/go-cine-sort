package thumb

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/model"
	"go-cine-sort/internal/netclient"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	log, err := logging.New("", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	log.SetLevel(logging.LevelError)
	s, err := Open(t.TempDir()+"/thumbs.db", log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// solidPNG builds a w×h PNG of one solid colour.
func solidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStoreCRUD(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	if ok, err := s.Exists(ctx, "p123"); err != nil || ok {
		t.Fatalf("Exists = %v, %v; want false, nil", ok, err)
	}

	rec := model.ThumbRecord{ID: "p123", MIME: "image/jpeg", Data: []byte{0xFF, 0xD8, 0xFF, 0xD9}}
	if err := s.Put(ctx, rec); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "p123")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "p123" || !bytes.Equal(got.Data, rec.Data) || got.FileSize != int64(len(rec.Data)) {
		t.Errorf("Get = %+v, want id=p123 with %d bytes", got, len(rec.Data))
	}
	if got.CreatedAt == "" {
		t.Error("Put should stamp created_at")
	}

	// Replace updates in place.
	rec2 := model.ThumbRecord{ID: "p123", MIME: "image/jpeg", Data: []byte{0x01, 0x02}}
	if err := s.Put(ctx, rec2); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].FileSize != 2 {
		t.Errorf("List after replace = %+v, want 1 row of 2 bytes", list)
	}

	st, err := s.Stats(ctx)
	if err != nil || st.Total != 1 || st.TotalBytes != 2 {
		t.Errorf("Stats = %+v, %v; want total=1 bytes=2", st, err)
	}

	deleted, err := s.Delete(ctx, "p123")
	if err != nil || !deleted {
		t.Fatalf("Delete = %v, %v; want true, nil", deleted, err)
	}
	deleted, err = s.Delete(ctx, "p123")
	if err != nil || deleted {
		t.Fatalf("second Delete = %v, %v; want false, nil", deleted, err)
	}
}

func TestStoreListKeyword(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	_ = s.Put(ctx, model.ThumbRecord{ID: "p111", MIME: "image/jpeg", Data: []byte{0x01}, SourceURL: "https://img.example/p111.jpg"})
	_ = s.Put(ctx, model.ThumbRecord{ID: "p222", MIME: "image/jpeg", Data: []byte{0x02}, SourceURL: "https://img.example/other.jpg"})

	list, err := s.List(ctx, "p111", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "p111" {
		t.Errorf("keyword list = %+v, want only p111", list)
	}
	list, err = s.List(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Errorf("empty keyword list = %d, want 2", len(list))
	}
}

func TestStoreImportExportDedup(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	_ = s.Put(ctx, model.ThumbRecord{ID: "existing", MIME: "image/jpeg", Data: []byte{0x0A}})

	dataB64 := base64.StdEncoding.EncodeToString([]byte{0x01, 0x02, 0x03})
	file := []model.ExportedThumb{
		{ID: "existing", DataB64: dataB64},   // already stored -> skip
		{ID: "new1", DataB64: dataB64},       // import
		{ID: "new1", DataB64: dataB64},       // duplicate in file -> skip
		{ID: "", DataB64: dataB64},           // no id -> skip
		{ID: "bad", DataB64: "not-base64!!"}, // undecodable -> skip
	}
	res, err := s.Import(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 5 || res.Imported != 1 || res.Skipped != 4 {
		t.Errorf("Import = %+v, want total=5 imported=1 skipped=4", res)
	}

	out, err := s.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 {
		t.Fatalf("ExportAll = %d, want 2", len(out))
	}
	for _, item := range out {
		if _, err := base64.StdEncoding.DecodeString(item.DataB64); err != nil {
			t.Errorf("exported %s has invalid base64: %v", item.ID, err)
		}
	}
}

// servePNG starts a local HTTP server that returns src for any GET.
func servePNG(t *testing.T, src []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(src)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGenerateFromRemoteSource(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	log, _ := logging.New("", nil)
	t.Cleanup(func() { _ = log.Close() })
	g := NewGenerator(s, netclient.New(log), log, 200)

	srv := servePNG(t, solidPNG(t, 800, 1200))

	url, err := g.EnsureThumb(ctx, "p2638827823", srv.URL+"/poster.png")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "data:image/jpeg;base64,") {
		t.Errorf("data URL prefix = %.30s", url)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/jpeg;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("stored thumbnail is not valid JPEG: %v", err)
	}
	if img.Bounds().Dy() != 200 || img.Bounds().Dx() != 133 {
		t.Errorf("scaled size = %v, want 133x200 (aspect kept, both dims <= 200)", img.Bounds())
	}

	// Second call must hit the cache and not regenerate (a bogus URL still
	// succeeds, proving no second download happens).
	st, _ := s.Stats(ctx)
	if st.Total != 1 {
		t.Fatalf("stats after first generate = %+v, want 1 row", st)
	}
	url2, err := g.EnsureThumb(ctx, "p2638827823", srv.URL+"/other.png")
	if err != nil || url2 != url {
		t.Errorf("cached EnsureThumb = %v, %v; want same data URL", url2, err)
	}

	// GetMeta reports stored dimensions without the image bytes.
	meta, err := g.GetMeta(ctx, "p2638827823")
	if err != nil || meta == nil {
		t.Fatalf("GetMeta = %+v, %v; want stored record", meta, err)
	}
	if meta.Width != 133 || meta.Height != 200 || len(meta.Data) != 0 {
		t.Errorf("GetMeta dims = %dx%d data=%d, want 133x200 with no bytes", meta.Width, meta.Height, len(meta.Data))
	}
	missing, err := g.GetMeta(ctx, "absent")
	if err != nil || missing != nil {
		t.Errorf("GetMeta(absent) = %+v, %v; want nil, nil", missing, err)
	}
}

func TestGenerateRejectsBadID(t *testing.T) {
	s := newTestStore(t)
	log, _ := logging.New("", nil)
	t.Cleanup(func() { _ = log.Close() })
	g := NewGenerator(s, nil, log, 0)
	if _, err := g.EnsureThumb(context.Background(), "../etc/passwd", ""); err == nil {
		t.Fatal("expected path-like id to be rejected")
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"//img.example/a.jpg": "https://img.example/a.jpg",
		"img.example/a.jpg":   "https://img.example/a.jpg",
		"https://img/a.jpg":   "https://img/a.jpg",
		"":                    "",
	}
	for in, want := range cases {
		if got := normalizeURL(in); got != want {
			t.Errorf("normalizeURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGenerateSmallImageKeepsSize(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	log, _ := logging.New("", nil)
	t.Cleanup(func() { _ = log.Close() })
	g := NewGenerator(s, netclient.New(log), log, 200)

	srv := servePNG(t, solidPNG(t, 100, 150))
	if _, err := g.EnsureThumb(ctx, "small1", srv.URL+"/small.png"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "small1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 100 || got.Height != 150 {
		t.Errorf("small image dims = %dx%d, want 100x150 (no upscale)", got.Width, got.Height)
	}
}

// 横图同样受上限约束：宽度超过上限时按最长边等比缩到 200。
func TestGenerateWideImageCappedByWidth(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	log, _ := logging.New("", nil)
	t.Cleanup(func() { _ = log.Close() })
	g := NewGenerator(s, netclient.New(log), log, 200)

	srv := servePNG(t, solidPNG(t, 600, 300))
	if _, err := g.EnsureThumb(ctx, "wide1", srv.URL+"/wide.png"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "wide1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 200 || got.Height != 100 {
		t.Errorf("wide image dims = %dx%d, want 200x100 (width capped, aspect kept)", got.Width, got.Height)
	}
}
