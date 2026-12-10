// Package diskguard frees regenerable caches when the app volume runs low.
package diskguard

import (
	"log"
	"os"
	"path/filepath"
)

// ThresholdPercent is the used-disk percentage that triggers a cleanup.
const ThresholdPercent = 90

// UsageFunc reports used and total bytes of the volume holding path.
type UsageFunc func(path string) (used, total uint64, err error)

// Result describes one cleanup; Cleared is false when nothing was removed.
type Result struct {
	BeforePercent int
	AfterPercent  int
	Freed         int64
}

// cacheDirNames are WebView2 folders that hold only regenerable data.
var cacheDirNames = map[string]bool{
	"Cache":             true,
	"Code Cache":        true,
	"GPUCache":          true,
	"DawnGraphiteCache": true,
	"DawnWebGPUCache":   true,
	"GrShaderCache":     true,
	"ShaderCache":       true,
}

// CacheDirs lists the directories MaybeClear may empty: the whole app
// cache dir plus allowlisted WebView2 cache folders of every profile.
func CacheDirs(dataDir, cacheDir string, accountIDs []string) []string {
	var dirs []string
	if cacheDir != "" {
		dirs = append(dirs, cacheDir)
	}
	if dataDir == "" {
		return dirs
	}
	for _, id := range accountIDs {
		root := filepath.Join(dataDir, "profiles", id, "EBWebView")
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				log.Printf("diskguard: walk %s: %v", path, err)
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if cacheDirNames[d.Name()] {
				dirs = append(dirs, path)
				return filepath.SkipDir
			}
			return nil
		})
	}
	return dirs
}

// MaybeClear empties the caches when the volume holding dataDir is at or
// above ThresholdPercent. It reports false below the threshold or when the
// volume cannot be measured.
func MaybeClear(dataDir, cacheDir string, accountIDs []string, usage UsageFunc) (Result, bool) {
	used, total, err := usage(dataDir)
	if err != nil || total == 0 {
		return Result{}, false
	}
	before := percent(used, total)
	if before < ThresholdPercent {
		return Result{}, false
	}

	dirs := CacheDirs(dataDir, cacheDir, accountIDs)
	sizeBefore := totalSize(dirs)
	for _, dir := range dirs {
		clearDir(dir)
	}
	freed := sizeBefore - totalSize(dirs)

	after := before
	if used2, total2, err2 := usage(dataDir); err2 == nil && total2 > 0 {
		after = percent(used2, total2)
	}
	return Result{BeforePercent: before, AfterPercent: after, Freed: freed}, true
}

func percent(used, total uint64) int {
	if total == 0 {
		return 0
	}
	p := int(used * 100 / total)
	if p > 100 {
		p = 100
	}
	return p
}

// clearDir removes the entries of dir, best-effort: locked files stay and
// every failure is logged (the plan requires failures to be logged).
func clearDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("diskguard: cannot read %s: %v", dir, err)
		return
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if err := os.RemoveAll(path); err != nil {
			log.Printf("diskguard: cannot remove %s: %v", path, err)
		}
	}
}

func totalSize(dirs []string) int64 {
	var total int64
	for _, dir := range dirs {
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				log.Printf("diskguard: size %s: %v", path, err)
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if info, ierr := d.Info(); ierr == nil {
				total += info.Size()
			}
			return nil
		})
	}
	return total
}
