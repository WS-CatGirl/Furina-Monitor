package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// ---------- 服务探测 ----------

type ProbeTarget struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"` // tcp / http
	Target string `json:"target"`
}

type ProbeState struct {
	Target  ProbeTarget `json:"target"`
	OK      bool        `json:"ok"`
	Status  string      `json:"status"` // ok / down / pending
	Latency float64     `json:"latency"`
	Detail  string      `json:"detail"`
	Fails   int         `json:"fails"`
	Last    string      `json:"last"`
}

// 内置默认探测目标：本机 / 局域网 / 公网 / DNS / 外部网站 / Docker 服务 / CF 隧道。
// 注意：这些是本部署环境的目标；模板使用者应通过 PROBE_TARGETS_FILE 提供自己的 JSON 清单。
// 注意：dashboard 已迁到宿主机 systemd（非容器），桥接容器用 127.0.0.1:<发布端口>，
// host 网络服务用宿主 IP（192.168.1.245）。
func defaultProbeTargets() []ProbeTarget {
	return []ProbeTarget{
		{ID: "dashboard", Name: "仪表盘 API", Kind: "http", Target: "http://127.0.0.1:9000/api/health"},
		{ID: "nginx", Name: "Nginx", Kind: "http", Target: "https://192.168.1.245/"},
		{ID: "gitea", Name: "Gitea (本机)", Kind: "http", Target: "http://127.0.0.1:3000/"},
		{ID: "dockge", Name: "Dockge", Kind: "http", Target: "http://192.168.1.245:5001/"},
		{ID: "filebrowser", Name: "Filebrowser", Kind: "http", Target: "http://127.0.0.1:8000/"},
		{ID: "qbittorrent", Name: "qBittorrent", Kind: "http", Target: "http://192.168.1.245:8080/"},
		{ID: "ddnsgo", Name: "ddns-go", Kind: "http", Target: "http://192.168.1.245:9876/"},
		{ID: "postgres", Name: "PostgreSQL", Kind: "tcp", Target: "127.0.0.1:5432"},
		{ID: "aria2", Name: "Aria2 RPC", Kind: "tcp", Target: "127.0.0.1:6800"},
		{ID: "gateway", Name: "局域网网关", Kind: "tcp", Target: "192.168.1.1:80"},
		{ID: "dns1", Name: "DNS 119.29.29.29", Kind: "tcp", Target: "119.29.29.29:53"},
		{ID: "dns2", Name: "DNS 223.5.5.5", Kind: "tcp", Target: "223.5.5.5:53"},
		{ID: "doh", Name: "DNS DoH (doh.pub)", Kind: "http", Target: "https://doh.pub/dns-query?name=example.com&type=A"},
		{ID: "www", Name: "CF Tunnel (www)", Kind: "http", Target: "https://www.ws-catgirl.top/"},
		{ID: "gitea-web", Name: "Gitea (公网)", Kind: "http", Target: "https://gitea.ws-catgirl.top/"},
		{ID: "vps-ssh", Name: "VPS SSH", Kind: "tcp", Target: "64.178.99.8:58721"},
		{ID: "gitea-ssh", Name: "Gitea SSH (frp)", Kind: "tcp", Target: "64.178.99.8:2222"},
		{ID: "monitor", Name: "Monitor (公网)", Kind: "http", Target: "https://monitor.ws-catgirl.top/"},
		{ID: "monitor-v6", Name: "Monitor (IPv6 直连)", Kind: "http", Target: "https://ipv6-monitor.ws-catgirl.top/"},
	}
}

// loadProbeTargets：优先读取 PROBE_TARGETS_FILE（JSON 数组），否则用内置默认。
// 模板使用者只需提供自己的 probes.json 即可让探测页适配自己的机器。
func loadProbeTargets() []ProbeTarget {
	file := os.Getenv("PROBE_TARGETS_FILE")
	if file == "" {
		return defaultProbeTargets()
	}
	data, err := os.ReadFile(file)
	if err != nil {
		log.Printf("probe: 读取 %s 失败（%v），使用内置目标", file, err)
		return defaultProbeTargets()
	}
	var list []ProbeTarget
	if err := json.Unmarshal(data, &list); err != nil || len(list) == 0 {
		log.Printf("probe: 解析 %s 失败（%v），使用内置目标", file, err)
		return defaultProbeTargets()
	}
	log.Printf("probe: 已加载 %d 个自定义探测目标（%s）", len(list), file)
	return list
}

var probeTargets = loadProbeTargets()

var (
	probeMu    sync.Mutex
	probeState = map[string]*ProbeState{}
)

var (
	// ntfy 告警端点：全部由环境变量提供（模板使用者填自己的），未配置则禁用推送。
	// NTFY_URLS：逗号分隔的 topic 完整 URL，如 https://ntfy.example.com/alerts
	ntfyURLs = parseEnvList(os.Getenv("NTFY_URLS"))
	ntfyUser = os.Getenv("NTFY_USER")
	ntfyPass = os.Getenv("NTFY_PASSWORD")
)

// parseEnvList 把逗号分隔的环境变量拆成去空白的列表。
func parseEnvList(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ntfyClient：共享连接池 + 强制 IPv4（避免 AAAA 查询偶发超时），超时放宽到 15s。
var ntfyClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp4", addr)
		},
		TLSHandshakeTimeout: 8 * time.Second,
		MaxIdleConns:        4,
		IdleConnTimeout:     60 * time.Second,
	},
}

// probeHTTPClient：全局共享，复用 TCP/TLS 连接（原实现每次探测都新建 Transport，空闲连接易堆积）。
var probeHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     60 * time.Second,
	},
}

type ntfyEndpoint struct {
	fails       int
	cooldownEnd time.Time
}

var (
	ntfyMu        sync.Mutex
	ntfyEndpoints = map[string]*ntfyEndpoint{}
)

// ntfyCoolingDown 判断端点是否处于失败冷却期（连续失败 5 次后冷却 10 分钟）。
func ntfyCoolingDown(u string) bool {
	ntfyMu.Lock()
	defer ntfyMu.Unlock()
	ep := ntfyEndpoints[u]
	return ep != nil && time.Now().Before(ep.cooldownEnd)
}

func ntfyMarkResult(u string, ok bool) {
	ntfyMu.Lock()
	defer ntfyMu.Unlock()
	ep := ntfyEndpoints[u]
	if ep == nil {
		ep = &ntfyEndpoint{}
		ntfyEndpoints[u] = ep
	}
	if ok {
		ep.fails = 0
		ep.cooldownEnd = time.Time{}
		return
	}
	ep.fails++
	if ep.fails >= 5 {
		ep.cooldownEnd = time.Now().Add(10 * time.Minute)
		ep.fails = 0
		log.Printf("pushNtfy %s: endpoint cooling down for 10m after repeated failures", u)
	}
}

// pushNtfyAll 同时推送所有配置的 ntfy 端点（任一端点失败不影响另一端，每端点最多尝试 3 次）。
// 未配置 NTFY_URLS 时静默跳过。
func pushNtfyAll(title, body, priority, tags string) {
	if len(ntfyURLs) == 0 {
		return
	}
	for _, u := range ntfyURLs {
		if ntfyCoolingDown(u) {
			continue
		}
		var ok bool
		for attempt := 1; attempt <= 3 && !ok; attempt++ {
			req, err := http.NewRequest("POST", u, strings.NewReader(body))
			if err != nil {
				break
			}
			req.Header.Set("Title", title)
			req.Header.Set("Priority", priority)
			if tags != "" {
				req.Header.Set("Tags", tags)
			}
			req.SetBasicAuth(ntfyUser, ntfyPass)
			resp, err := ntfyClient.Do(req)
			if err != nil {
				log.Printf("pushNtfy %s (attempt %d): %v", u, attempt, err)
				if attempt < 3 {
					time.Sleep(1500 * time.Millisecond)
				}
				continue
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			ok = true
		}
		ntfyMarkResult(u, ok)
	}
}

func pushNtfy(title, body string) {
	go pushNtfyAll(title, body, "high", "")
}

func probeOne(t ProbeTarget) (bool, float64, string) {
	start := time.Now()
	switch t.Kind {
	case "tcp":
		conn, err := net.DialTimeout("tcp", t.Target, 3*time.Second)
		if err != nil {
			return false, 0, err.Error()
		}
		conn.Close()
		return true, float64(time.Since(start).Milliseconds()), ""
	case "http":
		resp, err := probeHTTPClient.Get(t.Target)
		if err != nil {
			return false, 0, err.Error()
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		lat := float64(time.Since(start).Milliseconds())
		ok := resp.StatusCode < 500
		detail := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if !ok {
			return false, lat, detail
		}
		return true, lat, detail
	}
	return false, 0, "unknown kind"
}

func probeRound() {
	now := time.Now().Format("15:04:05")
	type res struct {
		t   ProbeTarget
		ok  bool
		lat float64
		det string
	}
	results := make([]res, len(probeTargets))
	var wg sync.WaitGroup
	for i, t := range probeTargets {
		wg.Add(1)
		go func(i int, t ProbeTarget) {
			defer wg.Done()
			ok, lat, det := probeOne(t)
			results[i] = res{t: t, ok: ok, lat: lat, det: det}
		}(i, t)
	}
	wg.Wait()

	probeMu.Lock()
	defer probeMu.Unlock()
	for _, r := range results {
		prev := probeState[r.t.ID]
		fails := 0
		if !r.ok {
			if prev != nil {
				fails = prev.Fails + 1
			} else {
				fails = 1
			}
		}
		status := "ok"
		if !r.ok {
			status = "up-fail"
			if fails >= 3 {
				status = "down"
			}
		}
		// 状态转换推送（down 只推一次；恢复推一次）
		if prev != nil {
			wasDown := prev.Status == "down"
			nowDown := status == "down"
			if !wasDown && nowDown {
				pushNtfy("服务探测失败: "+r.t.Name, "目标: "+r.t.Target+"\n错误: "+r.det+"\n连续失败: "+fmt.Sprint(fails)+" 次")
			} else if wasDown && r.ok {
				pushNtfy("服务已恢复: "+r.t.Name, "目标: "+r.t.Target+"\n延迟: "+fmt.Sprintf("%.0f ms", r.lat))
			}
		}
		probeState[r.t.ID] = &ProbeState{
			Target:  r.t,
			OK:      r.ok,
			Status:  status,
			Latency: r.lat,
			Detail:  r.det,
			Fails:   fails,
			Last:    now,
		}
	}
}

func probeLoop() {
	for {
		probeRound()
		time.Sleep(2 * time.Second)
	}
}

func probesSnapshot() []ProbeState {
	probeMu.Lock()
	defer probeMu.Unlock()
	out := make([]ProbeState, 0, len(probeTargets))
	for _, t := range probeTargets {
		if s := probeState[t.ID]; s != nil {
			out = append(out, *s)
		} else {
			out = append(out, ProbeState{Target: t, Status: "pending", Detail: "等待首轮"})
		}
	}
	return out
}

var _ = base64.StdEncoding // 保留 base64 供后续告警扩展
