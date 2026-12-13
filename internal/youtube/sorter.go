// Package youtube implements the YouTube archive sorter: files named
// "<uploader> - <title> (...).<ext>" inside a source directory are grouped by
// uploader and moved into <root>/<uploader>/ subdirectories, where <root> is
// the configured target or, when empty, the source directory itself.
package youtube

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go-cine-sort/internal/config"
)

// uploaderPattern matches the "uploader - " prefix of a yt-dlp style filename.
// Example: SomeChannel - Video Title (20240101) [1080p].mp4
var uploaderPattern = regexp.MustCompile(`^(?P<uploader>.+?) - `)

// MovePlan describes one file that would be moved.
type MovePlan struct {
	Filename     string `json:"filename"`
	SourceDir    string `json:"sourceDir"`
	Uploader     string `json:"uploader"`
	DestUploader string `json:"destUploader"`
	DestFilename string `json:"destFilename"`
	DestDir      string `json:"destDir"`
	DestPath     string `json:"destPath"`
}

// PlanResult is the outcome of a preview scan.
type PlanResult struct {
	Moves     []MovePlan `json:"moves"`
	Conflicts []string   `json:"conflicts"`
	Unmatched []string   `json:"unmatched"`
}

// ConflictAction decides what happens when the destination file already exists.
type ConflictAction string

const (
	ConflictSkip      ConflictAction = "skip"
	ConflictOverwrite ConflictAction = "overwrite"
)

// ParseUploader extracts the uploader segment from a filename. It returns an
// empty string when the name does not follow the "<uploader> - " convention.
func ParseUploader(filename string) string {
	m := uploaderPattern.FindStringSubmatch(filename)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// renameFilename replaces the leading uploader segment of a yt-dlp style
// filename with the mapped name, keeping the " - <title>" suffix intact.
// Names without a mapping are returned unchanged.
func renameFilename(name, uploader, destUploader string) string {
	if uploader == destUploader {
		return name
	}
	idx := strings.Index(name, " - ")
	if idx < 0 {
		return name
	}
	return destUploader + name[idx:]
}

// Plan scans sourceDir and classifies every regular file into moves,
// destination conflicts and names that do not match the convention. Rename
// rules are applied to the parsed uploader before the destination is computed;
// unmatched names are kept as-is.
// EffectiveTargetBase returns the archive root: the explicit target when set,
// otherwise the source directory so uploader subfolders are created alongside
// the files being archived.
func EffectiveTargetBase(sourceDir, targetBase string) string {
	sourceDir = strings.TrimSpace(sourceDir)
	targetBase = strings.TrimSpace(targetBase)
	if targetBase == "" {
		return sourceDir
	}
	return targetBase
}

func Plan(sourceDir, targetBase string, rules []config.UploaderRenameRule) (*PlanResult, error) {
	sourceDir = strings.TrimSpace(sourceDir)
	targetBase = EffectiveTargetBase(sourceDir, targetBase)
	if sourceDir == "" {
		return nil, fmt.Errorf("源目录不能为空")
	}
	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("读取源目录失败: %w", err)
	}

	// Build the from -> to lookup once instead of scanning rules per file.
	renames := make(map[string]string, len(rules))
	for _, rule := range rules {
		to := strings.TrimSpace(rule.To)
		if to == "" {
			continue
		}
		for _, from := range rule.From {
			name := strings.TrimSpace(from)
			if name != "" {
				renames[name] = to
			}
		}
	}

	result := &PlanResult{Moves: []MovePlan{}, Conflicts: []string{}, Unmatched: []string{}}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		uploader := ParseUploader(name)
		if uploader == "" {
			result.Unmatched = append(result.Unmatched, name)
			continue
		}
		destUploader := uploader
		if to, ok := renames[uploader]; ok {
			destUploader = to
		}
		destFilename := renameFilename(name, uploader, destUploader)
		plan := MovePlan{
			Filename:     name,
			SourceDir:    sourceDir,
			Uploader:     uploader,
			DestUploader: destUploader,
			DestFilename: destFilename,
			DestDir:      filepath.Join(targetBase, destUploader),
			DestPath:     filepath.Join(targetBase, destUploader, destFilename),
		}
		result.Moves = append(result.Moves, plan)
		if _, err := os.Stat(plan.DestPath); err == nil {
			result.Conflicts = append(result.Conflicts, name)
		}
	}
	return result, nil
}

// ProgressFunc receives each finished file with its error ("" on success).
type ProgressFunc func(index, total int, plan MovePlan, moveErr string)

// Sort moves the planned files. Conflicting destinations are resolved with the
// given action: skipped or overwritten. Directories are created on demand.
func Sort(moves []MovePlan, conflicts []string, action ConflictAction, onProgress ProgressFunc) (success, skipped, failed int, err error) {
	conflictSet := make(map[string]bool, len(conflicts))
	for _, c := range conflicts {
		conflictSet[c] = true
	}

	total := len(moves)
	for i, plan := range moves {
		moveErr := ""
		if conflictSet[plan.Filename] && action == ConflictSkip {
			skipped++
			moveErr = "目标已存在，已跳过"
		} else {
			moveErr = move(plan)
			if moveErr == "" {
				success++
			} else {
				failed++
			}
		}
		if onProgress != nil {
			onProgress(i+1, total, plan, moveErr)
		}
	}
	return success, skipped, failed, nil
}

func move(plan MovePlan) string {
	if err := os.MkdirAll(plan.DestDir, 0o755); err != nil {
		return fmt.Sprintf("创建目录失败: %v", err)
	}
	// os.Rename fails across volumes; fall back to copy+delete.
	err := os.Rename(plan.SourceDir+string(os.PathSeparator)+plan.Filename, plan.DestPath)
	if err == nil {
		return ""
	}
	if linkErr := copyFile(plan.SourceDir+string(os.PathSeparator)+plan.Filename, plan.DestPath); linkErr != nil {
		return fmt.Sprintf("移动失败: %v", linkErr)
	}
	if err := os.Remove(plan.SourceDir + string(os.PathSeparator) + plan.Filename); err != nil {
		return fmt.Sprintf("复制成功但删除源文件失败: %v", err)
	}
	return ""
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".cinesort-tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
