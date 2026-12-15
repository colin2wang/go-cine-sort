// Package service orchestrates the two processing pipelines (batch and
// single-SID) and publishes progress/results to the Wails frontend.
package service

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"go-cine-sort/internal/cache"
	"go-cine-sort/internal/config"
	"go-cine-sort/internal/douban"
	"go-cine-sort/internal/imdb"
	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/model"
	"go-cine-sort/internal/netclient"
	"go-cine-sort/internal/organizer"
	"go-cine-sort/internal/scanner"
	"go-cine-sort/internal/store"
	"go-cine-sort/internal/thumb"
)

// Events are optional callbacks wired to Wails runtime.EventsEmit by app.go.
type Events struct {
	Progress func(model.TaskProgress)
	Item     func(model.ProcessResult)
	Done     func(model.TaskSummary)
	Error    func(string)
}

type Service struct {
	cfg       *config.AppConfig
	log       *logging.Logger
	net       *netclient.Client
	httpCache *cache.Store
	scanner   *scanner.Scanner
	search    *douban.Search
	details   *douban.Details
	posters   *douban.Posters
	imdb      *imdb.Rating
	org       *organizer.Organizer
	store     *store.Store
	thumbs    *thumb.Store
	generator *thumb.Generator
	events    Events

	baseCtx context.Context
	mu      sync.Mutex
	cancel  context.CancelFunc
	running bool
}

func New(cfg *config.AppConfig, log *logging.Logger, events Events) (*Service, error) {
	net := netclient.New(log)
	httpCache := cache.New()
	net.SetCache(httpCache)
	scan, err := scanner.New(cfg, log)
	if err != nil {
		return nil, err
	}
	dbPath := filepath.Join(cfg.DataDir, "cine_sort.db")
	st, err := store.Open(dbPath, log)
	if err != nil {
		return nil, err
	}
	thumbPath := filepath.Join(cfg.DataDir, "thumbs.db")
	ts, err := thumb.Open(thumbPath, log)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	posters := douban.NewPosters(net, log)
	posters.SetFormat(cfg.PosterFormat)
	return &Service{
		cfg:       cfg,
		log:       log,
		net:       net,
		httpCache: httpCache,
		scanner:   scan,
		search:    douban.NewSearch(net, log),
		details:   douban.NewDetails(net, log),
		posters:   posters,
		imdb:      imdb.NewRating(net, log),
		org:       organizer.New(cfg, log),
		store:     st,
		thumbs:    ts,
		generator: thumb.NewGenerator(ts, net, log, cfg.ThumbHeight),
		events:    events,
		baseCtx:   context.Background(),
	}, nil
}

func (s *Service) Close() error {
	err := s.store.Close()
	if terr := s.thumbs.Close(); terr != nil && err == nil {
		err = terr
	}
	return err
}

// SetContext supplies the Wails application context used for event emission
// and as the parent of every cancellable task.
func (s *Service) SetContext(ctx context.Context) {
	if ctx != nil {
		s.baseCtx = ctx
	}
}

func (s *Service) Config() *config.AppConfig { return s.cfg }

// ReloadConfig applies a saved configuration without restarting the app.
func (s *Service) ReloadConfig(cfg *config.AppConfig) error {
	if err := s.scanner.Refresh(cfg); err != nil {
		return err
	}
	s.cfg = cfg
	s.org.SetConfig(cfg)
	s.posters.SetFormat(cfg.PosterFormat)
	s.generator.SetMaxHeight(cfg.ThumbHeight)
	return nil
}

func (s *Service) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *Service) ScanDirectory(ctx context.Context, dir string, recursive bool) ([]model.MovieFileInfo, error) {
	return s.scanner.ScanDirectory(ctx, dir, recursive)
}

func (s *Service) InfoForPaths(paths []string) []model.MovieFileInfo {
	return s.scanner.InfoForPaths(paths)
}

func (s *Service) ListHistory(ctx context.Context, keyword string) ([]model.MovieRecord, error) {
	return s.store.ListHistory(ctx, keyword)
}

func (s *Service) GetHistoryDetail(ctx context.Context, sid string) (model.MovieDetail, error) {
	return s.store.GetDetail(ctx, sid)
}

// UpdateMovie edits an existing movie record; awards and poster rows are
// preserved untouched.
func (s *Service) UpdateMovie(ctx context.Context, d model.MovieDetail) error {
	return s.store.UpdateMovie(ctx, d)
}

// DeleteMovie removes a movie record by SID.
func (s *Service) DeleteMovie(ctx context.Context, sid string) (bool, error) {
	return s.store.DeleteMovie(ctx, sid)
}

// ExportDatabase loads every movie record for the JSON export format.
func (s *Service) ExportDatabase(ctx context.Context) ([]model.ExportedMovie, error) {
	return s.store.ExportAll(ctx)
}

// FetchPosterImage downloads an image URL (with the poster CDN fallback) and
// returns it as a data URL so the frontend can preview it in an internal
// window without touching the external browser.
func (s *Service) FetchPosterImage(ctx context.Context, rawURL string) (string, error) {
	return s.posters.FetchImage(ctx, rawURL)
}

// FetchPosterFile reads an already-downloaded poster from disk (inside the
// application data directory) and returns it as a data URL for the internal
// preview window.
func (s *Service) FetchPosterFile(ctx context.Context, localPath string) (string, error) {
	return s.posters.FetchLocalImage(s.cfg.DataDir, localPath)
}

// ImportDatabase inserts movies that are not in the database yet. SIDs that
// already exist are skipped (deduplication), both against the database and
// within the import file itself (only the first occurrence of a SID imports).
func (s *Service) ImportDatabase(ctx context.Context, movies []model.ExportedMovie) (model.ImportResult, error) {
	result := model.ImportResult{Total: len(movies)}
	firstIndex := make(map[string]int, len(movies))
	for i, m := range movies {
		if m.SID == "" {
			continue
		}
		if _, ok := firstIndex[m.SID]; !ok {
			firstIndex[m.SID] = i
		}
	}
	sids := make([]string, 0, len(firstIndex))
	for sid := range firstIndex {
		sids = append(sids, sid)
	}
	existing, err := s.store.ExistingSIDs(ctx, sids)
	if err != nil {
		return result, err
	}
	for i, m := range movies {
		if m.SID == "" {
			continue
		}
		if _, ok := existing[m.SID]; ok {
			result.Skipped++ // already in the database
			continue
		}
		if firstIndex[m.SID] != i {
			result.Skipped++ // duplicate SID inside the import file
			continue
		}
		if _, err := s.store.SaveMovie(ctx, m.MovieDetails, m.DirectoryPath); err != nil {
			return result, err
		}
		// SaveMovie 不覆盖 poster_urls（避免清空保留海报），导入时显式写入。
		if err := s.store.SetPosterURLs(ctx, m.SID, m.PosterURLs); err != nil {
			return result, err
		}
		result.Imported++
	}
	return result, nil
}

func (s *Service) Stats(ctx context.Context) (model.HistoryStats, error) {
	return s.store.Stats(ctx)
}

// EnsureThumbnail returns the data URL for one image-name keyed thumbnail,
// generating and storing it on first miss. The source is always the remote URL;
// local poster files are never read.
func (s *Service) EnsureThumbnail(ctx context.Context, id, sourceURL string) (string, error) {
	return s.generator.EnsureThumb(ctx, id, sourceURL)
}

// ThumbMeta returns stored thumbnail metadata (dimensions + source URL) for one
// image name without the image bytes, or nil when the thumbnail is not stored.
func (s *Service) ThumbMeta(ctx context.Context, id string) (*model.ThumbRecord, error) {
	return s.generator.GetMeta(ctx, id)
}

// ThumbList returns thumbnail metadata (newest first); withData embeds the JPEG
// bytes so the caller can render data URLs without a second round trip.
func (s *Service) ThumbList(ctx context.Context, keyword string, withData bool) ([]model.ThumbRecord, error) {
	return s.thumbs.List(ctx, keyword, withData)
}

// ThumbStats reports thumbnail database counters.
func (s *Service) ThumbStats(ctx context.Context) (model.ThumbStats, error) {
	st, err := s.thumbs.Stats(ctx)
	if err != nil {
		return st, err
	}
	st.DatabasePath = filepath.Join(s.cfg.DataDir, "thumbs.db")
	return st, nil
}

// DeleteThumb removes one thumbnail by image name.
func (s *Service) DeleteThumb(ctx context.Context, id string) (bool, error) {
	return s.thumbs.Delete(ctx, id)
}

// ExportThumbs loads every thumbnail (base64 bytes) for the JSON export format.
func (s *Service) ExportThumbs(ctx context.Context) ([]model.ExportedThumb, error) {
	return s.thumbs.ExportAll(ctx)
}

// ImportThumbs inserts thumbnails not stored yet, deduplicating by id against
// the database and within the file (first occurrence wins).
func (s *Service) ImportThumbs(ctx context.Context, thumbs []model.ExportedThumb) (model.ImportResult, error) {
	return s.thumbs.Import(ctx, thumbs)
}

// CacheList returns summaries of all cached HTTP responses.
func (s *Service) CacheList() []cache.Summary { return s.httpCache.List() }

// CacheEntry returns one cached HTTP response body by key.
func (s *Service) CacheEntry(key string) (*cache.Entry, bool) {
	return s.httpCache.GetEntry(key)
}

// CacheStats reports cache size counters.
func (s *Service) CacheStats() cache.Stats { return s.httpCache.Stats() }

// CacheClear drops every cached response.
func (s *Service) CacheClear() { s.httpCache.Clear() }

func (s *Service) emitProgress(p model.TaskProgress) {
	if s.events.Progress != nil {
		s.events.Progress(p)
	}
}
func (s *Service) emitItem(r model.ProcessResult) {
	if s.events.Item != nil {
		s.events.Item(r)
	}
}
func (s *Service) emitDone(summary model.TaskSummary) {
	if s.events.Done != nil {
		s.events.Done(summary)
	}
}
func (s *Service) emitError(message string) {
	s.log.Error("service", "%s", message)
	if s.events.Error != nil {
		s.events.Error(message)
	}
}

func (s *Service) begin() (context.Context, context.CancelFunc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil, nil, errors.New("已有任务正在运行，请先等待完成或取消")
	}
	ctx, cancel := context.WithCancel(s.baseCtx)
	s.running = true
	s.cancel = cancel
	return ctx, cancel, nil
}

func (s *Service) end(cancel context.CancelFunc) {
	s.mu.Lock()
	s.running = false
	s.cancel = nil
	s.mu.Unlock()
	cancel()
}

// CancelTask cancels the running pipeline (if any).
func (s *Service) CancelTask() bool {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// StartBatch launches the batch pipeline in the background and returns at
// once, so the Wails binding does not block the WebView.
func (s *Service) StartBatch(dir string, recursive bool, filePaths []string, overrides map[string]model.MovieInfoOverride) error {
	ctx, cancel, err := s.begin()
	if err != nil {
		return err
	}
	go func() {
		defer s.end(cancel)
		s.runBatch(ctx, dir, recursive, filePaths, overrides)
	}()
	return nil
}

// ProcessBySID runs synchronously for the single-movie page.
func (s *Service) ProcessBySID(sid string, outputDir string) (model.ProcessResult, error) {
	ctx, cancel, err := s.begin()
	if err != nil {
		return model.ProcessResult{}, err
	}
	defer s.end(cancel)

	s.emitProgress(model.TaskProgress{Total: 1, Stage: "抓取影片信息"})
	result := s.processSID(ctx, sid, nil, outputDir)
	s.emitItem(result)
	progress := model.TaskProgress{
		Total: 1, Completed: 1, Stage: "已完成", Percent: 100,
		Current: result.Title,
	}
	if result.Success {
		progress.Success = 1
	} else {
		progress.Failed = 1
	}
	s.emitProgress(progress)
	s.emitDone(model.TaskSummary{
		Total: 1, Processed: 1,
		Success: boolToInt(result.Success),
		Failed:  boolToInt(!result.Success),
	})
	return result, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
