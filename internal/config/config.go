// Package config loads and persists the application configuration as YAML in
// the executable's own directory, with embedded defaults as a safety net.
package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// UploaderRenameRule maps one or more original uploader names to a single
// canonical name used as the destination subdirectory during YouTube archiving.
type UploaderRenameRule struct {
	From []string `yaml:"from" json:"from"`
	To   string   `yaml:"to" json:"to"`
}

// UploaderRenameRules is the configured list of rename rules. It accepts both
// a YAML sequence of rules and the single-object shorthand shown below, while
// always encoding as an array for the frontend JSON contract:
//
//	uploader_rename:
//	  to: abc
//	  from: [abc1, abc2]
type UploaderRenameRules []UploaderRenameRule

// UnmarshalYAML implements yaml.Unmarshaler for both supported YAML shapes.
func (r *UploaderRenameRules) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.SequenceNode:
		var rules []UploaderRenameRule
		if err := node.Decode(&rules); err != nil {
			return err
		}
		*r = rules
	case yaml.MappingNode:
		var rule UploaderRenameRule
		if err := node.Decode(&rule); err != nil {
			return err
		}
		*r = UploaderRenameRules{rule}
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			*r = nil
			return nil
		}
		return fmt.Errorf("uploader_rename 必须是规则数组或单个规则对象")
	default:
		return fmt.Errorf("uploader_rename 必须是规则数组或单个规则对象")
	}
	return nil
}

type AppConfig struct {
	MovieFolder      string              `yaml:"movie_folder" json:"movieFolder"`
	YouTubeSourceDir string              `yaml:"youtube_source_dir" json:"youtubeSourceDir"`
	UploaderRename   UploaderRenameRules `yaml:"uploader_rename" json:"uploaderRename"`
	DirectoryFormat  string              `yaml:"directory_format" json:"directoryFormat"`
	Recursive        bool                `yaml:"recursive" json:"recursive"`
	PreferSourceDir  bool                `yaml:"prefer_source_dir" json:"preferSourceDir"`
	ArchiveMove      bool                `yaml:"archive_move" json:"archiveMove"`
	ConflictStrategy string              `yaml:"conflict_strategy" json:"conflictStrategy"`
	CreateRatingFile bool                `yaml:"create_rating_file" json:"createRatingFile"`
	CreateSIDFile    bool                `yaml:"create_sid_file" json:"createSidFile"`
	DownloadPosters  bool                `yaml:"download_posters" json:"downloadPosters"`
	PosterFormat     string              `yaml:"poster_format" json:"posterFormat"`
	FetchIMDb        bool                `yaml:"fetch_imdb" json:"fetchImdb"`
	Extensions       []string            `yaml:"extensions" json:"extensions"`
	CleanupPatterns  []string            `yaml:"cleanup_patterns" json:"cleanupPatterns"`
	TechPatterns     []string            `yaml:"tech_patterns" json:"techPatterns"`
	LanguagePatterns []string            `yaml:"language_patterns" json:"languagePatterns"`

	// Resolved paths are runtime-only and never persisted.
	ConfigPath string `yaml:"-" json:"configPath"`
	DataDir    string `yaml:"-" json:"dataDir"`
}

// Dir returns the application data directory: the directory containing the
// running executable, so all generated files stay next to the program (portable)
// instead of under the user's AppData\Roaming.
func Dir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	return filepath.Dir(exe), nil
}

// FallbackDir returns the fallback organizing directory: a "downloads"
// subdirectory next to the executable. The folder itself may not exist; the
// caller is responsible for creating it when used.
func FallbackDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "downloads"), nil
}

func Path() (string, error) {
	return ConfigsDir()
}

// ConfigsDir returns the directory holding the per-domain configuration files
// (movie.yml / video.yml / youtube.yml), next to the executable for portability.
func ConfigsDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "configs"), nil
}

// configFiles maps each config file name to the AppConfig it persists.
func configSections(cfg *AppConfig) map[string]any {
	type movieSection struct {
		MovieFolder      string `yaml:"movie_folder"`
		DirectoryFormat  string `yaml:"directory_format"`
		Recursive        bool   `yaml:"recursive"`
		PreferSourceDir  bool   `yaml:"prefer_source_dir"`
		ArchiveMove      bool   `yaml:"archive_move"`
		ConflictStrategy string `yaml:"conflict_strategy"`
		CreateRatingFile bool   `yaml:"create_rating_file"`
		CreateSIDFile    bool   `yaml:"create_sid_file"`
		DownloadPosters  bool   `yaml:"download_posters"`
		PosterFormat     string `yaml:"poster_format"`
		FetchIMDb        bool   `yaml:"fetch_imdb"`
	}
	type videoSection struct {
		Extensions       []string `yaml:"extensions"`
		CleanupPatterns  []string `yaml:"cleanup_patterns"`
		TechPatterns     []string `yaml:"tech_patterns"`
		LanguagePatterns []string `yaml:"language_patterns"`
	}
	type youtubeSection struct {
		YouTubeSourceDir string              `yaml:"youtube_source_dir"`
		UploaderRename   UploaderRenameRules `yaml:"uploader_rename"`
	}
	return map[string]any{
		"movie.yml": movieSection{
			MovieFolder:      cfg.MovieFolder,
			DirectoryFormat:  cfg.DirectoryFormat,
			Recursive:        cfg.Recursive,
			PreferSourceDir:  cfg.PreferSourceDir,
			ArchiveMove:      cfg.ArchiveMove,
			ConflictStrategy: cfg.ConflictStrategy,
			CreateRatingFile: cfg.CreateRatingFile,
			CreateSIDFile:    cfg.CreateSIDFile,
			DownloadPosters:  cfg.DownloadPosters,
			PosterFormat:     cfg.PosterFormat,
			FetchIMDb:        cfg.FetchIMDb,
		},
		"video.yml": videoSection{
			Extensions:       cfg.Extensions,
			CleanupPatterns:  cfg.CleanupPatterns,
			TechPatterns:     cfg.TechPatterns,
			LanguagePatterns: cfg.LanguagePatterns,
		},
		"youtube.yml": youtubeSection{
			YouTubeSourceDir: cfg.YouTubeSourceDir,
			UploaderRename:   cfg.UploaderRename,
		},
	}
}

func fileHeaders() map[string]string {
	return map[string]string{
		"movie.yml":   "# Cine Sort 电影配置 — 由「设置 · 电影」页生成，也可手工编辑\n# 目录名模板可用变量：{chinese_title} / {english_title} / {year}\n\n",
		"video.yml":   "# Cine Sort 视频配置 — 由「设置 · 视频」页生成，也可手工编辑\n\n",
		"youtube.yml": "# Cine Sort YouTube 配置 — 由「设置 · YouTube」页生成，也可手工编辑\n\n",
	}
}

// Load reads the per-domain config files under configs/. Missing keys keep
// their embedded default values; if none of the files exist, they are created
// from the defaults (or migrated from a legacy config.yml) on first run.
func Load() (*AppConfig, error) {
	cfg, err := Defaults()
	if err != nil {
		return nil, err
	}

	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	cdir, err := ConfigsDir()
	if err != nil {
		return nil, err
	}
	cfg.ConfigPath = cdir
	cfg.DataDir = dir

	files := configSections(&cfg)
	loaded := false
	for name := range files {
		data, err := os.ReadFile(filepath.Join(cdir, name))
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, fmt.Errorf("read config %s: %w", name, err)
			}
			continue
		}
		loaded = true
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", name, err)
		}
	}

	// No configs/ files yet: migrate a legacy config.yml, or write defaults.
	if !loaded {
		legacy, err := os.ReadFile(filepath.Join(dir, "config.yml"))
		switch {
		case err == nil:
			if err := yaml.Unmarshal(legacy, &cfg); err != nil {
				return nil, fmt.Errorf("parse legacy config.yml: %w", err)
			}
		case os.IsNotExist(err):
			if err := Save(&cfg); err != nil {
				return nil, err
			}
			return &cfg, nil
		default:
			return nil, fmt.Errorf("read legacy config.yml: %w", err)
		}
	}

	// Resolved fields are never taken from user input.
	cfg.ConfigPath = cdir
	cfg.DataDir = dir
	cfg.normalize()
	return &cfg, nil
}

// Save persists the configuration as per-domain files under configs/,
// creating the directory when needed. A legacy config.yml is left untouched.
func Save(cfg *AppConfig) error {
	cdir, err := ConfigsDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cdir, 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	cfg.normalize()

	files := configSections(cfg)
	headers := fileHeaders()
	for name, section := range files {
		out, err := yaml.Marshal(section)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", name, err)
		}
		content := append([]byte(headers[name]), out...)
		path := filepath.Join(cdir, name)
		// 内容未变化时跳过写入，避免不必要地更新无关配置文件。
		if data, err := os.ReadFile(path); err == nil && bytes.Equal(data, content) {
			continue
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return fmt.Errorf("write config %s: %w", name, err)
		}
	}
	cfg.ConfigPath = cdir
	cfg.DataDir, _ = Dir()
	return nil
}

func (c *AppConfig) normalize() {
	if strings.TrimSpace(c.DirectoryFormat) == "" {
		c.DirectoryFormat = DefaultDirectoryFormat
	}
	switch c.ConflictStrategy {
	case "rename", "skip", "overwrite":
	default:
		c.ConflictStrategy = DefaultConflictStrategy
	}
	if len(c.Extensions) == 0 {
		if rules, err := defaultRules(); err == nil {
			c.Extensions = append([]string(nil), rules.Extensions...)
		}
	}
	seen := make(map[string]struct{}, len(c.Extensions))
	normalized := make([]string, 0, len(c.Extensions))
	for _, ext := range c.Extensions {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		normalized = append(normalized, e)
	}
	c.Extensions = normalized
	c.UploaderRename = normalizeUploaderRenames(c.UploaderRename)
}

// normalizeUploaderRenames drops rules without a target or any source name,
// trims whitespace and removes duplicate source names. An empty result stays
// an empty (non-nil) slice so the frontend receives [] instead of null.
func normalizeUploaderRenames(rules UploaderRenameRules) UploaderRenameRules {
	out := make(UploaderRenameRules, 0, len(rules))
	for _, rule := range rules {
		to := strings.TrimSpace(rule.To)
		if to == "" {
			continue
		}
		from := make([]string, 0, len(rule.From))
		seen := make(map[string]struct{}, len(rule.From))
		for _, name := range rule.From {
			n := strings.TrimSpace(name)
			if n == "" {
				continue
			}
			if _, ok := seen[n]; ok {
				continue
			}
			seen[n] = struct{}{}
			from = append(from, n)
		}
		if len(from) == 0 {
			continue
		}
		out = append(out, UploaderRenameRule{From: from, To: to})
	}
	return out
}

// Validate rejects values that would make the pipeline fail at runtime.
// MovieFolder 为空或不存在均允许：运行时会回退到 FallbackDir（exe 目录下 downloads）。
func (c *AppConfig) Validate() error {
	if !strings.Contains(c.DirectoryFormat, "{chinese_title}") &&
		!strings.Contains(c.DirectoryFormat, "{english_title}") &&
		!strings.Contains(c.DirectoryFormat, "{year}") {
		return fmt.Errorf("目录名模板至少需要一个变量")
	}
	switch c.PosterFormat {
	case "", "none", "png", "jpg":
	default:
		return fmt.Errorf("海报转换格式仅支持 不转换/png/jpg，收到 %q", c.PosterFormat)
	}
	return nil
}

// CompiledRules caches every regexp used by the scanner. Compiling once avoids
// O(files × patterns) work on the hot path.
type CompiledRules struct {
	Extensions      map[string]bool
	Cleanup         *regexp.Regexp
	SiteMarkers     *regexp.Regexp
	TagSegments     *regexp.Regexp
	Year            *regexp.Regexp
	Separators      *regexp.Regexp
	Spaces          *regexp.Regexp
	ChineseSegments *regexp.Regexp
	NonWordOrSpace  *regexp.Regexp
}

func mustCompile(expr string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid regexp %q: %w", expr, err)
	}
	return re, nil
}

// CompileRules builds the merged, case-insensitive cleanup regexp plus the
// scanner's fixed regexps.
func CompileRules(c *AppConfig) (*CompiledRules, error) {
	r := &CompiledRules{Extensions: make(map[string]bool, len(c.Extensions))}
	for _, ext := range c.Extensions {
		r.Extensions[strings.ToLower(ext)] = true
	}

	all := make([]string, 0, len(c.CleanupPatterns)+len(c.TechPatterns)+len(c.LanguagePatterns))
	all = append(all, c.CleanupPatterns...)
	all = append(all, c.TechPatterns...)
	all = append(all, c.LanguagePatterns...)

	seen := make(map[string]bool, len(all))
	parts := make([]string, 0, len(all))
	for _, pattern := range all {
		if strings.TrimSpace(pattern) == "" || seen[pattern] {
			continue
		}
		seen[pattern] = true
		if _, err := regexp.Compile(pattern); err != nil {
			return nil, fmt.Errorf("配置中的清洗规则无效 %q: %w", pattern, err)
		}
		parts = append(parts, "("+pattern+")")
	}
	if len(parts) > 0 {
		cleanup, err := mustCompile("(?i:" + strings.Join(parts, "|") + ")")
		if err != nil {
			return nil, err
		}
		r.Cleanup = cleanup
	}

	var err error
	if r.Year, err = mustCompile(`(?:19|20)\d{2}`); err != nil {
		return nil, err
	}
	// Site markers plus their optional domain suffix, e.g. "阳光电影dygod.org".
	// Must run before TagSegments so the domain is consumed as one unit.
	siteMarkers := `阳光电影|最新电影|电影天堂|电影港|迅雷下载|磁力链接|YYeTs|韩剧精灵|人人影视制作`
	if r.SiteMarkers, err = mustCompile(`(?i)(?:` + siteMarkers + `)(?:[a-zA-Z0-9.-]*\.[a-zA-Z]{2,})?`); err != nil {
		return nil, err
	}
	// Chinese-tagged segments (subtitles / audio / version markers) must be
	// removed BEFORE ASCII keywords, otherwise Go's ASCII-only \b lets "HD"
	// match first and splits "HD国语中字无水印" into an undeletable remainder.
	tagWords := `阳光电影|最新电影|电影天堂|电影港|迅雷下载|磁力链接|YYeTs|韩剧精灵|人人影视制作|` +
		`国语|粤语|台配|日语|韩语|英语|法语|德语|俄语|西班牙语|泰语|菲律宾语|他加禄语|音轨|` +
		`中字|中英双字|双语|字幕|无水印|完整版|高清版|修复版|导演版|加长版`
	if r.TagSegments, err = mustCompile(`(?i)[^\s.\[\]()/\\]*(?:` + tagWords + `)[^\s.\[\]()/\\]*`); err != nil {
		return nil, err
	}
	if r.Separators, err = mustCompile(`[.\-_]+`); err != nil {
		return nil, err
	}
	if r.Spaces, err = mustCompile(`\s+`); err != nil {
		return nil, err
	}
	if r.ChineseSegments, err = mustCompile(`[\x{4e00}-\x{9fff}]+`); err != nil {
		return nil, err
	}
	if r.NonWordOrSpace, err = mustCompile(`[^\p{L}\p{N}_\s]`); err != nil {
		return nil, err
	}
	return r, nil
}
