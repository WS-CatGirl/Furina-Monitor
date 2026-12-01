package main

import (
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 存储分类扫描：只读遍历 SMB 共享目录，按扩展名归类统计占用。
// 后台每 30 分钟刷新一次，API 只读缓存。

type storageCat struct {
	Name  string  `json:"name"`
	Bytes int64   `json:"bytes"`
	Files int64   `json:"files"`
	Pct   float64 `json:"pct"`
}

type storageFile struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type storageDir struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

type storageResult struct {
	ScannedAt    string        `json:"scannedAt"`
	ElapsedSec   float64       `json:"elapsedSec"`
	TotalBytes   int64         `json:"totalBytes"`
	Files        int64         `json:"files"`
	Categories   []storageCat  `json:"categories"`
	TopDirs      []storageDir  `json:"topDirs"`
	LargestFiles []storageFile `json:"largestFiles"`
	Suggestions  []string      `json:"suggestions"`
}

// storageRoot：要扫描的共享根目录，可用 STORAGE_ROOT 覆盖（模板使用者改成自己的路径）。
var storageRoot = getenvDefault("STORAGE_ROOT", "/home/samba/shared")

var (
	storageMu    sync.RWMutex
	storageCache *storageResult
)

var storageCats = []struct {
	name string
	exts map[string]bool
}{
	{"图片", extSet("jpg", "jpeg", "png", "webp", "heic", "heif", "gif", "bmp", "tiff", "tif", "avif", "raw", "cr2", "nef", "arw", "dng")},
	{"视频", extSet("mp4", "mkv", "mov", "avi", "webm", "flv", "ts", "m2ts", "wmv", "mpg", "mpeg", "3gp", "rmvb")},
	{"音频", extSet("mp3", "flac", "wav", "aac", "ogg", "m4a", "wma", "opus", "ape", "alac")},
	{"文档", extSet("pdf", "doc", "docx", "txt", "md", "xls", "xlsx", "ppt", "pptx", "epub", "mobi", "azw3", "rtf", "odt", "csv")},
	{"代码/配置", extSet("go", "py", "js", "ts", "sh", "json", "yaml", "yml", "toml", "conf", "ini", "c", "h", "cpp", "rs", "java", "html", "css", "sql", "mk")},
	{"ISO 镜像", extSet("iso", "img", "vhd", "vdi", "vmdk", "vhdx")},
	{"压缩包", extSet("zip", "7z", "rar", "tar", "gz", "xz", "bz2", "zst")},
	{"安装包/程序", extSet("exe", "msi", "deb", "rpm", "apk", "jar", "dmg", "pkg", "appimage")},
}

func extSet(list ...string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, e := range list {
		m[e] = true
	}
	return m
}

func storageCatOf(ext string) string {
	if ext == "" {
		return "无扩展名"
	}
	for _, c := range storageCats {
		if c.exts[ext] {
			return c.name
		}
	}
	return "其他"
}

func scanStorage() *storageResult {
	t0 := time.Now()
	res := &storageResult{}
	catBytes := map[string]int64{}
	catFiles := map[string]int64{}
	topDirs := map[string]int64{}
	var largest []storageFile

	_ = filepath.WalkDir(storageRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, e := d.Info()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		sz := info.Size()
		res.TotalBytes += sz
		res.Files++
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(p), "."))
		cat := storageCatOf(ext)
		catBytes[cat] += sz
		catFiles[cat]++
		rel, _ := filepath.Rel(storageRoot, p)
		first := rel
		if i := strings.IndexByte(rel, os.PathSeparator); i > 0 {
			first = rel[:i]
		} else {
			first = "(根目录文件)"
		}
		topDirs[first] += sz
		largest = append(largest, storageFile{Path: rel, Bytes: sz})
		return nil
	})

	for name, b := range catBytes {
		pct := 0.0
		if res.TotalBytes > 0 {
			pct = float64(b) / float64(res.TotalBytes) * 100
		}
		res.Categories = append(res.Categories, storageCat{
			Name: name, Bytes: b, Files: catFiles[name], Pct: math.Round(pct*100) / 100,
		})
	}
	sort.Slice(res.Categories, func(i, j int) bool { return res.Categories[i].Bytes > res.Categories[j].Bytes })

	for name, b := range topDirs {
		res.TopDirs = append(res.TopDirs, storageDir{Name: name, Bytes: b})
	}
	sort.Slice(res.TopDirs, func(i, j int) bool { return res.TopDirs[i].Bytes > res.TopDirs[j].Bytes })
	if len(res.TopDirs) > 15 {
		res.TopDirs = res.TopDirs[:15]
	}

	sort.Slice(largest, func(i, j int) bool { return largest[i].Bytes > largest[j].Bytes })
	if len(largest) > 12 {
		largest = largest[:12]
	}
	res.LargestFiles = largest

	res.ScannedAt = time.Now().Format(time.RFC3339)
	res.ElapsedSec = math.Round(time.Since(t0).Seconds()*100) / 100
	res.Suggestions = storageSuggestions(res)
	return res
}

func storageSuggestions(res *storageResult) []string {
	if res.TotalBytes == 0 {
		return []string{"未扫描到数据（检查目录权限）"}
	}
	find := func(name string) storageCat {
		for _, c := range res.Categories {
			if c.Name == name {
				return c
			}
		}
		return storageCat{}
	}
	var out []string
	if c := find("ISO 镜像"); c.Pct >= 40 {
		out = append(out, fmt.Sprintf("ISO 镜像占 %.1f%%（%d 个，%s），可清理已装过或旧版本的镜像。",
			c.Pct, c.Files, humanSize(c.Bytes)))
	}
	if c := find("压缩包"); c.Pct >= 20 {
		out = append(out, fmt.Sprintf("压缩包占 %.1f%%（%d 个，%s），可检查是否有重复归档（例如两份 PE 工具）。",
			c.Pct, c.Files, humanSize(c.Bytes)))
	}
	if c := find("安装包/程序"); c.Pct >= 5 {
		out = append(out, fmt.Sprintf("安装包/程序占 %.1f%%（%d 个，%s），常用工具保留、旧安装包可删。",
			c.Pct, c.Files, humanSize(c.Bytes)))
	}
	if c := find("其他"); c.Pct >= 5 {
		out = append(out, fmt.Sprintf("「其他」占 %.1f%%（%d 个），多为未识别扩展名，可在「最大文件」里核对。",
			c.Pct, c.Files))
	}
	if len(out) == 0 {
		out = append(out, "存储结构健康，暂时没有可清理的大项。")
	}
	return out
}

func humanSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func storageLoop() {
	run := func() {
		res := scanStorage()
		storageMu.Lock()
		storageCache = res
		storageMu.Unlock()
		log.Printf("storage scan done: %.2f GB, %d files, %.2fs", float64(res.TotalBytes)/1e9, res.Files, res.ElapsedSec)
	}
	run()
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for range t.C {
		run()
	}
}

func handleStorage(w http.ResponseWriter, r *http.Request) {
	storageMu.RLock()
	res := storageCache
	storageMu.RUnlock()
	if res == nil {
		writeJSON(w, map[string]any{"error": "首次扫描中，请稍后刷新"})
		return
	}
	writeJSON(w, res)
}
