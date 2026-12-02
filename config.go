package main

import (
	"net/http"
	"os"
	"os/exec"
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

// capabilities 描述当前宿主机实际具备的能力，前端据此自动隐藏不可用的页面
// （例如没有 Docker 的机器不显示 Docker 页），实现「模板自适应」。
type capabilities struct {
	Docker bool `json:"docker"`
	UFW    bool `json:"ufw"`
	SMB    bool `json:"smb"`
	MySQL  bool `json:"mysql"`
	Agent  bool `json:"agent"`
}

// dashboardConfig 是前端启动时拉取的「站点配置」，让同一个二进制可以按
// 部署环境改变品牌、头像与模块可见性（模板化，方便别人复用）。
type dashboardConfig struct {
	Title        string       `json:"title"`
	User         string       `json:"user"`
	Brand        string       `json:"brand"`
	BrandSub     string       `json:"brandSub"`
	Avatar       string       `json:"avatar"`
	Modules      []string     `json:"modules"`
	BgVideo      bool         `json:"bgVideo"`
	LowBandwidth bool         `json:"lowBandwidth"`
	Capabilities capabilities `json:"capabilities"`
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

func detectCapabilities() capabilities {
	_, dockerErr := os.Stat("/var/run/docker.sock")
	_, ufwErr := exec.LookPath("ufw")
	_, smbErr := exec.LookPath("smbd")
	mysql := os.Getenv("MYSQL_DSN") != "" || os.Getenv("MYSQL_PASSWORD") != ""
	_, agentErr := os.Stat(helperSock)
	return capabilities{
		Docker: dockerErr == nil,
		UFW:    ufwErr == nil,
		SMB:    smbErr == nil,
		MySQL:  mysql,
		Agent:  agentErr == nil,
	}
}

var appConfig = dashboardConfig{
	Title:        getenvDefault("DASHBOARD_TITLE", "Furina Homelab"),
	User:         getenvDefault("DASHBOARD_USER", ""),
	Brand:        getenvDefault("DASHBOARD_BRAND", "Furina"),
	BrandSub:     getenvDefault("DASHBOARD_BRAND_SUB", "Homelab"),
	Avatar:       getenvDefault("DASHBOARD_AVATAR", ""),
	Modules:      parseModules(os.Getenv("DASHBOARD_MODULES")),
	BgVideo:      getenvDefault("DASHBOARD_BG_VIDEO", "1") != "0",
	LowBandwidth: getenvDefault("DASHBOARD_LOW_BANDWIDTH", "0") == "1",
	Capabilities: detectCapabilities(),
}

func handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, appConfig)
}
