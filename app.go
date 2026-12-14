package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	appbridge "go-cine-sort/internal/app"
	"go-cine-sort/internal/cache"
	"go-cine-sort/internal/config"
	"go-cine-sort/internal/folder"
	"go-cine-sort/internal/logging"
	"go-cine-sort/internal/model"
	"go-cine-sort/internal/service"
	"go-cine-sort/internal/youtube"
)

// App is the object bound to the Wails frontend. It owns the application
// lifetime and delegates all business logic to internal/service.
type App struct {
	ctx         context.Context
	application *application.App
	cfg         *config.AppConfig
	log         *logging.Logger
	svc         *service.Service
	initErr     error
}

func NewApp() *App {
	return &App{}
}

// SetApplication injects the wails application handle used for events and dialogs.
func (a *App) SetApplication(app *application.App) {
	a.application = app
}

// cancelRunningTask aborts a running pipeline task, e.g. when the window closes.
func (a *App) cancelRunningTask() {
	if a.svc != nil && a.svc.IsRunning() {
		_ = a.svc.CancelTask()
	}
}

// ServiceStartup is called by Wails when the service registers.
func (a *App) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	a.ctx = ctx

	cfg, err := config.Load()
	if err != nil {
		// A broken user config must not prevent the window from opening.
		fmt.Fprintf(os.Stderr, "配置加载失败，使用内置默认值: %v\n", err)
		def, defErr := config.Defaults()
		if defErr != nil {
			a.initErr = defErr
			return nil
		}
		def.ConfigPath, _ = config.Path()
		def.DataDir, _ = config.Dir()
		cfg = &def
	}
	a.cfg = cfg

	log, err := logging.New(filepath.Join(cfg.DataDir, "logs"), appbridge.LogSink(a.application))
	if err != nil {
		fmt.Fprintf(os.Stderr, "日志初始化失败: %v\n", err)
		log, _ = logging.New("", appbridge.LogSink(a.application))
	}
	a.log = log

	svc, err := service.New(a.cfg, log, appbridge.Events(a.application))
	if err != nil {
		a.initErr = fmt.Errorf("服务初始化失败: %w", err)
		log.Error("app", "%v", a.initErr)
		return nil
	}
	svc.SetContext(ctx)
	a.svc = svc
	log.Info("app", "Cine Sort 已启动，配置文件 %s", cfg.ConfigPath)
	return nil
}

// ServiceShutdown is called by Wails on application exit.
func (a *App) ServiceShutdown() {
	if a.svc != nil {
		_ = a.svc.Close()
	}
	if a.log != nil {
		_ = a.log.Close()
	}
}

func (a *App) ready() error {
	if a.initErr != nil {
		return a.initErr
	}
	if a.svc == nil {
		return errors.New("后端服务尚未就绪")
	}
	return nil
}

// Ping is a connectivity self-check used by the frontend.
func (a *App) Ping() string {
	return "pong"
}

// SetLogLevel adjusts the logger's minimum level at runtime (DEBUG / INFO /
// WARN / ERROR). The choice is session-only; restarts return to INFO.
func (a *App) SetLogLevel(level string) {
	if a.log == nil {
		return
	}
	l := logging.ParseLevel(level)
	a.log.SetLevel(l)
	a.log.Info("app", "日志级别已切换为 %s", l)
}

func (a *App) GetConfig() (config.AppConfig, error) {
	if a.cfg == nil {
		return config.Defaults()
	}
	return *a.cfg, nil
}

func (a *App) GetDefaults() (config.AppConfig, error) {
	return config.Defaults()
}

// SaveConfig validates, persists and hot-reloads the configuration.
func (a *App) SaveConfig(cfg config.AppConfig) (config.AppConfig, error) {
	if err := a.ready(); err != nil {
		return cfg, err
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	// Never trust paths supplied by the frontend.
	dir, err := config.Dir()
	if err != nil {
		return cfg, err
	}
	cfg.DataDir = dir
	cfg.ConfigPath, _ = config.ConfigsDir()
	if err := config.Save(&cfg); err != nil {
		return cfg, err
	}
	if err := a.svc.ReloadConfig(&cfg); err != nil {
		return cfg, err
	}
	a.cfg = &cfg
	a.log.Info("app", "配置已保存并生效")
	return cfg, nil
}

// SelectDirectory opens a native folder picker.
func (a *App) SelectDirectory(current string) (string, error) {
	dir, err := a.application.Dialog.OpenFile().
		SetTitle("选择电影目录").
		SetDirectory(current).
		CanChooseDirectories(true).
		CanChooseFiles(false).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(dir) == "" {
		return current, nil
	}
	return dir, nil
}

func (a *App) ScanDirectory(dir string, recursive bool) ([]model.MovieFileInfo, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.ScanDirectory(a.ctx, dir, recursive)
}

func (a *App) StartBatch(dir string, recursive bool, filePaths []string, overrides map[string]model.MovieInfoOverride) error {
	if err := a.ready(); err != nil {
		return err
	}
	if strings.TrimSpace(dir) == "" {
		dir = a.cfg.MovieFolder
	}
	return a.svc.StartBatch(dir, recursive, filePaths, overrides)
}

func (a *App) ProcessBySID(sid string) (model.ProcessResult, error) {
	if err := a.ready(); err != nil {
		return model.ProcessResult{}, err
	}
	sid = strings.TrimSpace(sid)
	if !onlyDigits(sid) {
		return model.ProcessResult{}, fmt.Errorf("SID 必须是数字，收到 %q", sid)
	}
	return a.svc.ProcessBySID(sid)
}

func onlyDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (a *App) CancelTask() bool {
	if a.svc == nil {
		return false
	}
	return a.svc.CancelTask()
}

// PlanYouTubeSort previews the YouTube archive operation without moving files.
func (a *App) PlanYouTubeSort(sourceDir, targetBase string) (*youtube.PlanResult, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.PlanYouTubeSort(sourceDir, targetBase)
}

// StartYouTubeSort launches the YouTube archive task in the background.
func (a *App) StartYouTubeSort(sourceDir, targetBase, conflictAction string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if conflictAction != string(youtube.ConflictOverwrite) {
		conflictAction = string(youtube.ConflictSkip)
	}
	return a.svc.StartYouTubeSort(sourceDir, targetBase, youtube.ConflictAction(conflictAction))
}

// ScanMediaFiles lists video files with tags and rename plans.
func (a *App) ScanMediaFiles(dir string, recursive bool) ([]service.MediaFileMeta, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.ScanMediaFiles(dir, recursive)
}

// UpdateMediaTags writes title/comment tags to one video file.
func (a *App) UpdateMediaTags(path string, title, comment string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.UpdateMediaTags(path, title, comment)
}

// StartMediaRename launches the batch rename task in the background.
func (a *App) StartMediaRename(dir string, recursive bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.svc.StartMediaRename(dir, recursive)
}

func (a *App) IsRunning() bool {
	return a.svc != nil && a.svc.IsRunning()
}

func (a *App) ListHistory(keyword string) ([]model.MovieRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.ListHistory(a.ctx, keyword)
}

// DatabaseDetail returns one movie record with all child rows for editing.
func (a *App) DatabaseDetail(sid string) (model.MovieDetail, error) {
	if err := a.ready(); err != nil {
		return model.MovieDetail{}, err
	}
	return a.svc.GetHistoryDetail(a.ctx, sid)
}

// DatabaseUpdate applies edits to an existing movie record. Records cannot be
// created here: the SID must already exist.
func (a *App) DatabaseUpdate(d model.MovieDetail) (model.MovieDetail, error) {
	if err := a.ready(); err != nil {
		return d, err
	}
	if err := a.svc.UpdateMovie(a.ctx, d); err != nil {
		return d, err
	}
	a.log.Info("app", "数据库记录已更新 SID %s", d.SID)
	return a.svc.GetHistoryDetail(a.ctx, d.SID)
}

// DatabaseDelete removes a movie record by SID.
func (a *App) DatabaseDelete(sid string) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	deleted, err := a.svc.DeleteMovie(a.ctx, sid)
	if err == nil && deleted {
		a.log.Info("app", "数据库记录已删除 SID %s", sid)
	}
	return deleted, err
}

// DatabaseExport asks for a JSON file path and writes every movie record to
// it. Returns an empty path when the dialog is cancelled.
func (a *App) DatabaseExport() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	path, err := a.application.Dialog.SaveFile().
		SetMessage("导出数据库").
		SetFilename(fmt.Sprintf("cine-sort-export-%s.json", time.Now().Format("20060102-150405"))).
		AddFilter("JSON 数据文件", "*.json").
		CanCreateDirectories(true).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	movies, err := a.svc.ExportDatabase(a.ctx)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(model.DatabaseFile{Version: 1, Movies: movies}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化导出数据失败: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入导出文件失败: %w", err)
	}
	a.log.Info("app", "数据库已导出 %d 条记录到 %s", len(movies), path)
	return path, nil
}

// DatabaseImport asks for a JSON file, deduplicates by SID (records already in
// the database are skipped) and inserts the rest.
func (a *App) DatabaseImport() (model.ImportResult, error) {
	if err := a.ready(); err != nil {
		return model.ImportResult{}, err
	}
	path, err := a.application.Dialog.OpenFile().
		SetTitle("导入数据库").
		AddFilter("JSON 数据文件", "*.json").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		PromptForSingleSelection()
	if err != nil {
		return model.ImportResult{}, err
	}
	if strings.TrimSpace(path) == "" {
		return model.ImportResult{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return model.ImportResult{}, fmt.Errorf("读取导入文件失败: %w", err)
	}
	var file model.DatabaseFile
	if err := json.Unmarshal(data, &file); err != nil {
		return model.ImportResult{}, fmt.Errorf("解析导入文件失败: %w", err)
	}
	result, err := a.svc.ImportDatabase(a.ctx, file.Movies)
	if err == nil {
		a.log.Info("app", "数据库导入完成：共 %d 条，导入 %d 条，跳过 %d 条",
			result.Total, result.Imported, result.Skipped)
	}
	return result, err
}

func (a *App) GetHistoryDetail(sid string) (model.MovieDetail, error) {
	if err := a.ready(); err != nil {
		return model.MovieDetail{}, err
	}
	return a.svc.GetHistoryDetail(a.ctx, sid)
}

func (a *App) GetHistoryStats() (model.HistoryStats, error) {
	if err := a.ready(); err != nil {
		return model.HistoryStats{}, err
	}
	return a.svc.Stats(a.ctx)
}

// ListCache returns summaries of every cached HTTP response, newest first.
func (a *App) ListCache() ([]cache.Summary, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.CacheList(), nil
}

// GetCacheEntry returns one cached response (headers + body) by key.
func (a *App) GetCacheEntry(key string) (*cache.Entry, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	entry, ok := a.svc.CacheEntry(key)
	if !ok {
		return nil, errors.New("缓存条目不存在或已过期")
	}
	return entry, nil
}

// GetCacheStats reports cached entry count and total body bytes.
func (a *App) GetCacheStats() (cache.Stats, error) {
	if err := a.ready(); err != nil {
		return cache.Stats{}, err
	}
	return a.svc.CacheStats(), nil
}

// ClearCache drops every cached response.
func (a *App) ClearCache() error {
	if err := a.ready(); err != nil {
		return err
	}
	a.svc.CacheClear()
	a.log.Info("app", "HTTP 响应缓存已清空")
	return nil
}

// ListDirectory lists the files produced inside an organized directory.
func (a *App) ListDirectory(dir string) ([]string, error) {
	if strings.TrimSpace(dir) == "" {
		return []string{}, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取目录失败: %w", err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// OpenFolder reveals a directory in the native file manager, reusing an
// existing Explorer window when the directory is already open (Windows).
func (a *App) OpenFolder(path string) error {
	return folder.Open(path)
}

// OpenURL opens a link in the system default browser. The WebView blocks
// target=_blank navigation, so the frontend routes external links through
// here. Only http/https schemes are allowed.
func (a *App) OpenURL(rawURL string) error {
	u := strings.TrimSpace(rawURL)
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return fmt.Errorf("仅支持 http/https 链接，收到 %q", u)
	}
	return a.application.Browser.OpenURL(u)
}

// PreviewPoster downloads a poster image and returns it as a data URL so the
// frontend can show it in an internal preview window.
func (a *App) PreviewPoster(rawURL string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	u := strings.TrimSpace(rawURL)
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") &&
		!strings.HasPrefix(u, "//") {
		return "", fmt.Errorf("仅支持 http/https 链接，收到 %q", u)
	}
	dataURL, err := a.svc.FetchPosterImage(a.ctx, u)
	if err == nil {
		a.log.Info("app", "海报预览已加载 %s", u)
	}
	return dataURL, err
}

// PreviewPosterFile reads an already-downloaded poster from disk and returns it
// as a data URL, so archive thumbnails render without hitting the CDN (which
// blocks hotlinks). Paths outside the application data directory are rejected
// inside the service layer.
func (a *App) PreviewPosterFile(localPath string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dataURL, err := a.svc.FetchPosterFile(a.ctx, localPath)
	if err == nil {
		a.log.Info("app", "本地海报预览已加载 %s", localPath)
	}
	return dataURL, err
}

// EnsureThumbnail returns the data URL of a thumbnail database entry keyed by
// the source image name (e.g. "p2638827823"), generating and storing it on
// first miss. localPath (an already-downloaded poster) takes precedence over
// sourceURL.
func (a *App) EnsureThumbnail(id, localPath, sourceURL string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dataURL, err := a.svc.EnsureThumbnail(a.ctx, id, localPath, sourceURL)
	if err == nil {
		a.log.Info("app", "缩略图已就绪 %s", id)
	}
	return dataURL, err
}

// ListThumbnails returns thumbnail metadata (newest first); withData embeds the
// JPEG bytes so the management grid can render data URLs in one round trip.
func (a *App) ListThumbnails(keyword string, withData bool) ([]model.ThumbRecord, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.svc.ThumbList(a.ctx, keyword, withData)
}

// GetThumbStats reports thumbnail database counters.
func (a *App) GetThumbStats() (model.ThumbStats, error) {
	if err := a.ready(); err != nil {
		return model.ThumbStats{}, err
	}
	return a.svc.ThumbStats(a.ctx)
}

// DeleteThumbnail removes one thumbnail by image name.
func (a *App) DeleteThumbnail(id string) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	deleted, err := a.svc.DeleteThumb(a.ctx, id)
	if err == nil && deleted {
		a.log.Info("app", "缩略图已删除 %s", id)
	}
	return deleted, err
}

// ThumbExport asks for a JSON file path and writes every thumbnail (base64
// bytes) to it. Returns an empty path when the dialog is cancelled.
func (a *App) ThumbExport() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	path, err := a.application.Dialog.SaveFile().
		SetMessage("导出缩略图库").
		SetFilename(fmt.Sprintf("cine-sort-thumbs-%s.json", time.Now().Format("20060102-150405"))).
		AddFilter("JSON 数据文件", "*.json").
		CanCreateDirectories(true).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	thumbs, err := a.svc.ExportThumbs(a.ctx)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(model.ThumbDatabaseFile{Version: 1, Thumbs: thumbs}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化导出数据失败: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入导出文件失败: %w", err)
	}
	a.log.Info("app", "缩略图库已导出 %d 条到 %s", len(thumbs), path)
	return path, nil
}

// ThumbImport asks for a JSON file and inserts thumbnails whose ids are not
// stored yet (deduplicated by id, both against the database and within the file).
func (a *App) ThumbImport() (model.ImportResult, error) {
	if err := a.ready(); err != nil {
		return model.ImportResult{}, err
	}
	path, err := a.application.Dialog.OpenFile().
		SetTitle("导入缩略图库").
		AddFilter("JSON 数据文件", "*.json").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		PromptForSingleSelection()
	if err != nil {
		return model.ImportResult{}, err
	}
	if strings.TrimSpace(path) == "" {
		return model.ImportResult{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return model.ImportResult{}, fmt.Errorf("读取导入文件失败: %w", err)
	}
	var file model.ThumbDatabaseFile
	if err := json.Unmarshal(data, &file); err != nil {
		return model.ImportResult{}, fmt.Errorf("解析导入文件失败: %w", err)
	}
	result, err := a.svc.ImportThumbs(a.ctx, file.Thumbs)
	if err == nil {
		a.log.Info("app", "缩略图库导入完成：共 %d 条，导入 %d 条，跳过 %d 条",
			result.Total, result.Imported, result.Skipped)
	}
	return result, err
}
