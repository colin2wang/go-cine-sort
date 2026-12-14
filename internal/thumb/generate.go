package thumb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	// 注册 image.Decode 支持的解码器；豆瓣海报以 webp 为主。
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	_ "image/gif"

	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/model"
	"go-cine-sort/internal/netclient"
)

const (
	// DefaultMaxHeight is the default thumbnail cap; config thumb_height
	// overrides it. Images already at or below the cap are only re-encoded.
	DefaultMaxHeight = 200
	// jpegQuality balances size and quality for lossy thumbnails.
	jpegQuality = 82
	// maxSourceImageBytes caps the source so a huge file cannot exhaust
	// memory before scaling.
	maxSourceImageBytes = 32 << 20
)

// idRegexp validates the image-name key (e.g. "p2638827823"); anything else is
// rejected to keep the primary key sane.
var idRegexp = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Generator struct {
	store     *Store
	net       *netclient.Client
	log       *logging.Logger
	maxHeight int
}

// NewGenerator builds a thumbnail generator. maxHeight <= 0 falls back to
// DefaultMaxHeight.
func NewGenerator(store *Store, net *netclient.Client, log *logging.Logger, maxHeight int) *Generator {
	if maxHeight <= 0 {
		maxHeight = DefaultMaxHeight
	}
	return &Generator{store: store, net: net, log: log, maxHeight: maxHeight}
}

// SetMaxHeight updates the scaling cap after a config reload; values <= 0 fall
// back to DefaultMaxHeight.
func (g *Generator) SetMaxHeight(maxHeight int) {
	if maxHeight <= 0 {
		maxHeight = DefaultMaxHeight
	}
	g.maxHeight = maxHeight
}

// EnsureThumb returns the data URL for id, generating and storing the thumbnail
// on first miss. localPath (an already-downloaded poster file) takes precedence
// over sourceURL; at least one must resolve to readable image bytes.
func (g *Generator) EnsureThumb(ctx context.Context, id, localPath, sourceURL string) (string, error) {
	id = strings.TrimSpace(id)
	if !idRegexp.MatchString(id) {
		return "", fmt.Errorf("无效的图片名称: %q", id)
	}
	if rec, err := g.store.Get(ctx, id); err == nil && len(rec.Data) > 0 {
		return dataURL(rec.MIME, rec.Data), nil
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}

	src, err := g.readSource(ctx, localPath, sourceURL)
	if err != nil {
		return "", err
	}
	rec, err := g.build(id, src, sourceURL)
	if err != nil {
		return "", err
	}
	if err := g.store.Put(ctx, *rec); err != nil {
		return "", err
	}
	g.log.Info("thumb", "已生成缩略图 %s（%dx%d，%d 字节）", rec.ID, rec.Width, rec.Height, rec.FileSize)
	return dataURL(rec.MIME, rec.Data), nil
}

// readSource loads the original image bytes from a local file or a remote URL
// (with the Douban poster referer; no rate limit so batch generation stays fast).
func (g *Generator) readSource(ctx context.Context, localPath, sourceURL string) ([]byte, error) {
	if strings.TrimSpace(localPath) != "" {
		data, err := os.ReadFile(localPath)
		if err != nil {
			return nil, fmt.Errorf("读取本地海报失败: %w", err)
		}
		if len(data) == 0 || len(data) > maxSourceImageBytes {
			return nil, fmt.Errorf("本地海报为空或过大: %s", filepath.Base(localPath))
		}
		return data, nil
	}
	if strings.TrimSpace(sourceURL) == "" {
		return nil, fmt.Errorf("缺少本地路径与来源 URL，无法生成缩略图")
	}
	u := normalizeURL(sourceURL)
	opts := netclient.Options{
		Timeout:       30 * time.Second,
		Referer:       netclient.MovieReferer,
		SkipRateLimit: true,
	}
	resp, err := g.net.Open(ctx, http.MethodGet, u, nil, opts)
	if err != nil {
		return nil, fmt.Errorf("下载原图失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("下载原图失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取原图失败: %w", err)
	}
	if len(data) == 0 || len(data) > maxSourceImageBytes {
		return nil, fmt.Errorf("原图为空或过大: %s", path.Base(u))
	}
	return data, nil
}

// build decodes src, scales it so neither dimension exceeds maxHeight pixels
// (aspect kept, no upscale) and re-encodes it as lossy JPEG, returning the
// record to store (bytes not yet persisted).
func (g *Generator) build(id string, src []byte, sourceURL string) (*model.ThumbRecord, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("解码图片失败: %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("图片尺寸无效: %dx%d", w, h)
	}

	tw, th := w, h
	if w > g.maxHeight || h > g.maxHeight {
		scale := float64(g.maxHeight) / math.Max(float64(w), float64(h))
		tw = int(math.Round(float64(w) * scale))
		th = int(math.Round(float64(h) * scale))
		if tw < 1 {
			tw = 1
		}
		if th < 1 {
			th = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("编码 JPEG 失败: %w", err)
	}
	return &model.ThumbRecord{
		ID:        id,
		MIME:      "image/jpeg",
		Width:     tw,
		Height:    th,
		Data:      buf.Bytes(),
		SourceURL: sourceURL,
		FileSize:  int64(buf.Len()),
	}, nil
}

func dataURL(mime string, data []byte) string {
	if mime == "" {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// normalizeURL adds a missing scheme so stored scheme-less URLs still load.
func normalizeURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if !strings.Contains(u, "://") {
		return "https://" + u
	}
	return u
}
