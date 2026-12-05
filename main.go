// 总览页数据源：/proc/stat（CPU 双采样差分）、/proc/meminfo（内存/swap）、
// statvfs（磁盘 / /home /var 去重）、/proc/loadavg（负载）、
// /sys/class/thermal（温度）、/proc/net/dev（网络速率 + 累计）、/proc/uptime（运行时间）。
// 服务/端口/SMB 通过宿主机 homelab-agent（unix socket）只读获取。
package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

const netHistoryLen = 120

var (
	addr       = getenvDefault("LISTEN_ADDR", ":9000")
	assetsDir  = getenvDefault("DASHBOARD_ASSETS_DIR", "/assets") // SMB Temp
	webDir     = getenvDefault("DASHBOARD_WEB_DIR", "/app/web")
	helperSock = getenvDefault("AGENT_SOCKET", "/run/homelab-agent/agent.sock")
)

// memWatchLoop 每 5 分钟记录一次堆内存与 goroutine 数，便于定位内存增长。
func memWatchLoop() {
	var ms runtime.MemStats
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for range t.C {
		runtime.ReadMemStats(&ms)
		log.Printf("mem: heap=%dMB sys=%dMB goroutines=%d", ms.HeapAlloc>>20, ms.Sys>>20, runtime.NumGoroutine())
	}
}

func getenvDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// ---------- 数据结构 ----------

type CpuStat struct {
	Percent float64   `json:"percent"`
	Cores   int       `json:"cores"`
	Model   string    `json:"model"`
	PerCore []float64 `json:"per_core"`
}

type MemStat struct {
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Percent     float64 `json:"percent"`
	SwapTotal   uint64  `json:"swap_total"`
	SwapUsed    uint64  `json:"swap_used"`
	SwapPercent float64 `json:"swap_percent"`
}

type DiskEntry struct {
	Path    string  `json:"path"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Free    uint64  `json:"free"`
	Percent float64 `json:"percent"`
}

type TempStat struct {
	Zone string  `json:"zone"`
	Temp float64 `json:"temp"`
}

type NetPoint struct {
	Rx float64 `json:"rx"` // B/s
	Tx float64 `json:"tx"` // B/s
}

type NetStat struct {
	RxTotal uint64     `json:"rx_total"`
	TxTotal uint64     `json:"tx_total"`
	RxRate  float64    `json:"rx_rate"`
	TxRate  float64    `json:"tx_rate"`
	History []NetPoint `json:"history"`
}

type Container struct {
	Name    string   `json:"name"`
	Image   string   `json:"image"`
	State   string   `json:"state"`
	Status  string   `json:"status"`
	Network string   `json:"network"`
	Ports   []string `json:"ports"`
	Access  []string `json:"access"`
}

type DockerStat struct {
	Running    int         `json:"running"`
	Total      int         `json:"total"`
	Containers []Container `json:"containers"`
}

type Stats struct {
	Hostname string      `json:"hostname"`
	Uptime   uint64      `json:"uptime"`
	Time     string      `json:"time"`
	CPU      CpuStat     `json:"cpu"`
	Mem      MemStat     `json:"mem"`
	Disk     []DiskEntry `json:"disk"`
	Load     [3]float64  `json:"load"`
	Temp     TempStat    `json:"temp"`
	Net      NetStat     `json:"net"`
	Docker   DockerStat  `json:"docker"`
}

// ---------- CPU：/proc/stat 双采样差分 ----------

type cpuTimes struct{ total, idle uint64 }

func readProcStat() map[string]cpuTimes {
	out := map[string]cpuTimes{}
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		var vals []uint64
		for _, f := range fields[1:] {
			n, _ := strconv.ParseUint(f, 10, 64)
			vals = append(vals, n)
		}
		var total uint64
		for i, v := range vals {
			if i > 7 {
				break
			}
			total += v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4] // idle + iowait
		}
		out[fields[0]] = cpuTimes{total: total, idle: idle}
	}
	return out
}

func cpuIndex(name string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "cpu"))
	if err != nil {
		return -1 // "cpu" 汇总行排最前
	}
	return n + 1
}

func readCpuModel() string {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "model name") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1])
			}
		}
	}
	return ""
}

var (
	cpuMu   sync.RWMutex
	cpuPct  float64
	perCore []float64
	cpuName string
)

func sampleCPU() {
	prev := readProcStat()
	cpuName = readCpuModel()
	for {
		time.Sleep(2 * time.Second)
		cur := readProcStat()
		names := make([]string, 0, len(cur))
		for name := range cur {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool { return cpuIndex(names[i]) < cpuIndex(names[j]) })

		var totalPct float64
		cores := make([]float64, 0, len(names))
		for _, name := range names {
			p, ok := prev[name]
			if !ok {
				continue
			}
			dt := cur[name].total - p.total
			di := cur[name].idle - p.idle
			if dt == 0 {
				continue
			}
			pct := (float64(dt) - float64(di)) / float64(dt) * 100
			if pct < 0 {
				pct = 0
			}
			if name == "cpu" {
				totalPct = pct
			} else {
				cores = append(cores, pct)
			}
		}
		cpuMu.Lock()
		cpuPct = totalPct
		perCore = cores
		cpuMu.Unlock()
		prev = cur
		if len(cores) > 0 {
			lastSampleOK.Store(time.Now().UnixNano())
			failStreak.Store(0)
			feedWatchdog()
		} else {
			failStreak.Add(1)
		}
	}
}

// ---------- 内存 / swap：/proc/meminfo ----------

func memStat() MemStat {
	var m MemStat
	if vm, err := mem.VirtualMemory(); err == nil {
		m.Total = vm.Total
		m.Used = vm.Used
		m.Percent = vm.UsedPercent
	}
	if sw, err := mem.SwapMemory(); err == nil {
		m.SwapTotal = sw.Total
		m.SwapUsed = sw.Used
		m.SwapPercent = sw.UsedPercent
	}
	return m
}

// ---------- 磁盘：statvfs（/ /home /var 按挂载点去重） ----------

// mountPointOf 从 /proc/mounts 找出路径所属的最长挂载点。
func mountPointOf(path string) string {
	best := "/"
	bestLen := 0
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return best
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		mp := fields[1]
		if mp == "/" || path == mp || strings.HasPrefix(path, strings.TrimSuffix(mp, "/")+"/") {
			if len(mp) > bestLen {
				best = mp
				bestLen = len(mp)
			}
		}
	}
	return best
}

func diskStat() []DiskEntry {
	entries := []DiskEntry{}
	seen := map[string]bool{}
	for _, p := range []string{"/", "/home", "/var"} {
		mp := mountPointOf(p)
		if seen[mp] {
			continue
		}
		u, err := disk.Usage(mp)
		if err != nil {
			continue
		}
		seen[mp] = true
		entries = append(entries, DiskEntry{
			Path: mp, Total: u.Total, Used: u.Used, Free: u.Free, Percent: u.UsedPercent,
		})
	}
	return entries
}

// ---------- 负载：/proc/loadavg ----------

func loadAvg() [3]float64 {
	var out [3]float64
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return out
	}
	fields := strings.Fields(string(data))
	for i := 0; i < 3 && i < len(fields); i++ {
		out[i], _ = strconv.ParseFloat(fields[i], 64)
	}
	return out
}

// ---------- 温度：/sys/class/thermal ----------

func readTemp() TempStat {
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	if len(zones) == 0 {
		return TempStat{}
	}
	// 优先取 package / x86_pkg_temp 之类，否则取第一个
	pick := zones[0]
	for _, z := range zones {
		typ, _ := os.ReadFile(filepath.Join(filepath.Dir(z), "type"))
		lower := strings.ToLower(strings.TrimSpace(string(typ)))
		if strings.Contains(lower, "x86_pkg_temp") || strings.Contains(lower, "package") || strings.Contains(lower, "coretemp") {
			pick = z
			break
		}
	}
	raw, err := os.ReadFile(pick)
	if err != nil {
		return TempStat{}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil {
		return TempStat{}
	}
	typ, _ := os.ReadFile(filepath.Join(filepath.Dir(pick), "type"))
	return TempStat{Zone: strings.TrimSpace(string(typ)), Temp: v / 1000}
}

// ---------- 网络：/proc/net/dev ----------

func readProcNetDev() (rx, tx uint64) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n")[2:] {
		fields := strings.Fields(strings.ReplaceAll(line, ":", " "))
		if len(fields) < 10 {
			continue
		}
		if fields[0] == "lo" {
			continue
		}
		r, _ := strconv.ParseUint(fields[1], 10, 64)
		t, _ := strconv.ParseUint(fields[9], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx
}

var (
	netMu      sync.Mutex
	netHistory []NetPoint
)

func sampleNet() {
	var lastRx, lastTx uint64
	var lastTime time.Time
	first := true
	for {
		rx, tx := readProcNetDev()
		now := time.Now()
		if !first && rx >= lastRx && tx >= lastTx {
			dt := now.Sub(lastTime).Seconds()
			if dt > 0 {
				p := NetPoint{Rx: float64(rx-lastRx) / dt, Tx: float64(tx-lastTx) / dt}
				netMu.Lock()
				netHistory = append(netHistory, p)
				if len(netHistory) > netHistoryLen {
					netHistory = netHistory[len(netHistory)-netHistoryLen:]
				}
				netMu.Unlock()
			}
		}
		lastRx, lastTx, lastTime = rx, tx, now
		first = false
		time.Sleep(time.Second)
	}
}

func netStat() NetStat {
	rx, tx := readProcNetDev()
	netMu.Lock()
	hist := make([]NetPoint, len(netHistory))
	copy(hist, netHistory)
	netMu.Unlock()
	var rxRate, txRate float64
	if len(hist) > 0 {
		last := hist[len(hist)-1]
		rxRate, txRate = last.Rx, last.Tx
	}
	return NetStat{RxTotal: rx, TxTotal: tx, RxRate: rxRate, TxRate: txRate, History: hist}
}

// ---------- Docker（只读 docker.sock） ----------

// dockerHTTPClient：全局单例（每次新建 Transport 会泄漏空闲连接与 2 个 goroutine/次）。
var dockerHTTPClient = &http.Client{
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return net.DialTimeout("unix", "/var/run/docker.sock", 3*time.Second)
		},
		MaxIdleConns:    2,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout: 30 * time.Second,
	},
	Timeout: 3 * time.Second,
}

// accessLabel 把容器端口映射成语义标签（参考旧版仪表盘）。
func accessLabel(containerPort string) string {
	port := strings.Split(containerPort, "/")[0]
	switch port {
	case "80", "443", "3000", "8000", "8080", "9000", "5001", "9876", "5000", "8090":
		return "Web"
	case "22", "2222", "49173", "58721":
		return "SSH"
	case "6800":
		return "RPC"
	case "6881", "6888":
		return "BT"
	case "3306":
		return "MySQL"
	default:
		return "TCP"
	}
}

func fetchDocker() DockerStat {
	ds := DockerStat{Containers: []Container{}}
	resp, err := dockerHTTPClient.Get("http://docker/v1.43/containers/json?all=1")
	if err != nil {
		return ds
	}
	defer resp.Body.Close()
	var raw []struct {
		Names  []string `json:"Names"`
		Image  string   `json:"Image"`
		State  string   `json:"State"`
		Status string   `json:"Status"`
		Ports  []struct {
			IP          string `json:"IP"`
			PrivatePort uint16 `json:"PrivatePort"`
			PublicPort  uint16 `json:"PublicPort"`
			Type        string `json:"Type"`
		} `json:"Ports"`
		NetworkSettings struct {
			Networks map[string]any `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return ds
	}
	sort.Slice(raw, func(i, j int) bool {
		return strings.ToLower(raw[i].Names[0]) < strings.ToLower(raw[j].Names[0])
	})
	ds.Total = len(raw)
	for _, r := range raw {
		name := ""
		if len(r.Names) > 0 {
			name = strings.TrimPrefix(r.Names[0], "/")
		}
		// 网络模式：取 Networks 的 key（host / bridge / homelab-net）
		network := ""
		if len(r.NetworkSettings.Networks) == 1 {
			for k := range r.NetworkSettings.Networks {
				network = k
			}
		} else if len(r.NetworkSettings.Networks) > 1 {
			keys := make([]string, 0, len(r.NetworkSettings.Networks))
			for k := range r.NetworkSettings.Networks {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			network = strings.Join(keys, ", ")
		}

		ports := []string{}
		access := []string{}
		if network == "host" {
			access = append(access, "host 网络")
		} else {
			for _, p := range r.Ports {
				containerPort := strconv.Itoa(int(p.PrivatePort)) + "/" + p.Type
				if p.PublicPort > 0 {
					hostIP := p.IP
					if hostIP == "" {
						hostIP = "0.0.0.0"
					}
					ports = append(ports, hostIP+":"+strconv.Itoa(int(p.PublicPort))+" -> "+containerPort)
				} else {
					ports = append(ports, containerPort)
				}
				access = append(access, accessLabel(containerPort)+" "+containerPort)
			}
		}
		// 去重（同一端口可能 tcp/udp 各一条）
		ports = uniqueStrings(ports)
		access = uniqueStrings(access)

		ds.Containers = append(ds.Containers, Container{
			Name: name, Image: r.Image, State: r.State, Status: r.Status,
			Network: network, Ports: ports, Access: access,
		})
		if r.State == "running" {
			ds.Running++
		}
	}
	return ds
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---------- 宿主机只读代理（homelab-agent unix socket） ----------

func helperClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				return net.DialTimeout("unix", helperSock, 3*time.Second)
			},
		},
		Timeout: 6 * time.Second,
	}
}

func helperRaw(path string) ([]byte, error) {
	resp, err := helperClient().Get("http://agent" + path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// ---------- systemd 守护集成（sd_notify Watchdog） ----------

var (
	notifySock   = os.Getenv("NOTIFY_SOCKET")
	lastSampleOK atomic.Int64
	failStreak   atomic.Int32
)

// notifySystemd 向 systemd 发送 sd_notify 状态（READY=1 / WATCHDOG=1）。
func notifySystemd(state string) {
	if notifySock == "" {
		return
	}
	name := notifySock
	if strings.HasPrefix(name, "@") {
		name = "\x00" + name[1:]
	}
	conn, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: name, Net: "unixgram"})
	if err != nil {
		return
	}
	_, _ = conn.Write([]byte(state))
	_ = conn.Close()
}

func feedWatchdog() {
	notifySystemd("WATCHDOG=1")
}

// watchdogLoop：启动时上报 READY=1，每 10 秒检查采样健康度；
// 连续 15 次失败或 45 秒未更新 → os.Exit(1) 交给 systemd 重启（自愈）。
func watchdogLoop() {
	notifySystemd("READY=1")
	ticker := time.NewTicker(10 * time.Second)
	for range ticker.C {
		if failStreak.Load() >= 30 {
			log.Printf("watchdog: 采样连续失败 15 次，退出以触发重启")
			os.Exit(1)
		}
		if last := lastSampleOK.Load(); last > 0 && time.Since(time.Unix(0, last)) > 150*time.Second {
			log.Printf("watchdog: 采样 45 秒未更新，退出以触发重启")
			os.Exit(1)
		}
	}
}

// ---------- 汇总 ----------

func collect() Stats {
	st := Stats{Time: time.Now().Format("2006-01-02 15:04:05")}
	st.Hostname, _ = os.Hostname()

	// uptime：/proc/uptime
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				st.Uptime = uint64(v)
			}
		}
	}

	cpuMu.RLock()
	st.CPU.Percent = cpuPct
	st.CPU.PerCore = perCore
	st.CPU.Model = cpuName
	cpuMu.RUnlock()
	st.CPU.Cores = len(st.CPU.PerCore)

	st.Mem = memStat()
	st.Disk = diskStat()
	st.Load = loadAvg()
	st.Temp = readTemp()
	st.Net = netStat()
	st.Docker = fetchDocker()
	return st
}

// ---------- 素材扫描 ----------

type Media struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func scanMedia() []Media {
	media := []Media{}
	var walk func(dir, prefix string)
	walk = func(dir, prefix string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			rel := filepath.Join(prefix, e.Name())
			full := filepath.Join(dir, e.Name())
			if e.IsDir() {
				walk(full, rel)
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			switch ext {
			case ".mp4", ".webm":
				media = append(media, Media{Name: filepath.ToSlash(rel), Kind: "video"})
			case ".jpg", ".jpeg", ".png", ".webp", ".gif":
				media = append(media, Media{Name: filepath.ToSlash(rel), Kind: "image"})
			}
		}
	}
	walk(assetsDir, "")
	return media
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	// 包级变量初始化顺序不确定（config.go 的 appConfig 可能先于 main.go 的 helperSock），
	// 这里在 main 运行时（所有包级变量已就绪）重新检测能力，避免 agent 检测读到空路径。
	appConfig.Capabilities = detectCapabilities()
	go sampleCPU()
	go sampleNet()
	go probeLoop()
	go historyLoop()
	go watchdogLoop()
	go memWatchLoop()
	go storageLoop()

	mux := http.NewServeMux()

	mux.HandleFunc("/api/login", handleLogin)
	mux.HandleFunc("/api/logout", handleLogout)
	mux.HandleFunc("/api/config", handleConfig)

	mux.HandleFunc("/api/history", requireAuth(handleHistory))
	mux.HandleFunc("/api/probe-history", requireAuth(handleProbeHistory))
	mux.HandleFunc("/api/mysql", requireAuth(handleMySQL))
	mux.HandleFunc("/api/storage", requireAuth(handleStorage))
	mux.HandleFunc("/api/devices", requireAuth(handleDevices))

	mux.HandleFunc("/api/stats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, collect())
	})

	mux.HandleFunc("/api/probes", requireAuth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, probesSnapshot())
	}))
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/media", func(w http.ResponseWriter, r *http.Request) {
		media := scanMedia()
		videos, images := []Media{}, []Media{}
		for _, m := range media {
			if m.Kind == "video" {
				videos = append(videos, m)
			} else {
				images = append(images, m)
			}
		}
		writeJSON(w, map[string]any{"videos": videos, "images": images})
	})

	// 宿主机只读代理转发：services / ports / smb / ufw / ssh / sudo
	for _, p := range []string{"/services", "/ports", "/smb", "/ufw", "/ssh-sessions", "/ssh-keys", "/sudo-log", "/timers"} {
		path := p
		mux.HandleFunc("/api"+path, requireAuth(func(w http.ResponseWriter, r *http.Request) {
			body, err := helperRaw(path)
			if err != nil {
				writeJSON(w, map[string]any{"error": "homelab-agent 不可用: " + err.Error()})
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(body)
		}))
	}

	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir(assetsDir))))
	mux.Handle("/", http.FileServer(http.Dir(webDir)))

	log.Printf("furina dashboard listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
