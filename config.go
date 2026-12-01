package main

import (
	"net/http"
	"os"
	"strings"
)

// defaultModules 是全部页面（模块）的默认集合。
// 部署方可以通过 DASHBOARD_MODULES 环境变量裁剪，例如只保留
// overview,system,docker,probes。
var defaultModules = []string{
	"welcome", "overview", "system", "services", "docker", "timers",
	"ports", "firewall", "network", "probes",
	"ssh", "sudo", "smb",
	"history", "mysql", "storage",
}

// dashboardConfig 是前端启动时拉取的「站点配置」，让同一个二进制可以按
// 部署环境改变品牌、头像与模块可见性（模板化，方便别人复用）。
type dashboardConfig struct {
	Title    string   `json:"title"`
	User     string   `json:"user"`
	Brand    string   `json:"brand"`
	BrandSub string   `json:"brandSub"`
	Avatar   string   `json:"avatar"`
	Modules  []string `json:"modules"`
	BgVideo  bool     `json:"bgVideo"`
}

func parseModules(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultModules
	}
	known := make(map[string]bool, len(defaultModules))
	for _, m := range defaultModules {
		known[m] = true
	}
	out := make([]string, 0, len(defaultModules))
	for _, p := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" || !known[p] {
			continue
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return defaultModules
	}
	return out
}

var appConfig = dashboardConfig{
	Title:    getenvDefault("DASHBOARD_TITLE", "Furina Homelab"),
	User:     getenvDefault("DASHBOARD_USER", ""),
	Brand:    getenvDefault("DASHBOARD_BRAND", "Furina"),
	BrandSub: getenvDefault("DASHBOARD_BRAND_SUB", "Homelab"),
	Avatar:   getenvDefault("DASHBOARD_AVATAR", ""),
	Modules:  parseModules(os.Getenv("DASHBOARD_MODULES")),
	BgVideo:  getenvDefault("DASHBOARD_BG_VIDEO", "1") != "0",
}

func handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, appConfig)
}
