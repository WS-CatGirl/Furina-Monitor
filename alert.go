package main

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"
)

// ---------- 第七阶段：告警（状态机去重 + 恢复通知） ----------
// CPU >90% / 内存 >90% / 磁盘(/) >80% / 温度 >85℃ / 容器离线 /
// SSH 连接与断开 / SMB 登录登出与新设备 / 数据库不可达 → ntfy。
// 探测失败的告警由 probe.go 的状态机负责，这里不重复推送。

const (
	alertCPU   = 90.0 // %
	alertMem   = 90.0 // %
	alertDisk  = 80.0 // %
	alertTemp  = 85.0 // ℃
	alertEvery = 15 * time.Second
)

type alertState struct {
	firing bool
	since  time.Time
}

var (
	alertMu      sync.Mutex
	alertStates  = map[string]*alertState{}
	knownSSH     = map[string]bool{}
	sshInit      bool
	knownSMB     = map[string]bool{}
	knownSMBHost = map[string]bool{}
	smbInit      bool
)

// pushAlert 推送告警/恢复通知（标题 ASCII，正文中文）。
func pushAlert(title, body, priority, tags string) {
	go pushNtfyAll(title, body, priority, tags)
}

// alertOn 状态从正常变为告警时推送一次。
func alertOn(key, title, body string) {
	alertMu.Lock()
	st := alertStates[key]
	if st == nil {
		st = &alertState{}
		alertStates[key] = st
	}
	was := st.firing
	if !was {
		st.firing = true
		st.since = time.Now()
	}
	alertMu.Unlock()
	if !was {
		log.Printf("ALERT ON: %s", key)
		pushAlert(title, body, "high", "warning")
	}
}

// alertOff 状态从告警恢复时推送一次（幂等）。
func alertOff(key, title, body string) {
	alertMu.Lock()
	st := alertStates[key]
	if st == nil || !st.firing {
		alertMu.Unlock()
		return
	}
	st.firing = false
	alertMu.Unlock()
	log.Printf("ALERT OFF: %s", key)
	pushAlert(title, body, "default", "white_check_mark")
}

func alertLoop() {
	time.Sleep(20 * time.Second) // 等采样稳定
	ticker := time.NewTicker(alertEvery)
	for range ticker.C {
		checkAlerts()
	}
}

func checkAlerts() {
	st := collect()

	// CPU
	if st.CPU.Percent > alertCPU {
		alertOn("cpu", "CPU HIGH", fmt.Sprintf("CPU 使用率 %.1f%% 超过 90%%（%s）", st.CPU.Percent, st.Hostname))
	} else {
		alertOff("cpu", "CPU OK", fmt.Sprintf("CPU 使用率已恢复至 %.1f%%", st.CPU.Percent))
	}

	// 内存
	if st.Mem.Percent > alertMem {
		alertOn("mem", "MEMORY HIGH", fmt.Sprintf("内存使用率 %.1f%% 超过 90%%（已用 %.1f/%.1f GB）",
			st.Mem.Percent, float64(st.Mem.Used)/1e9, float64(st.Mem.Total)/1e9))
	} else {
		alertOff("mem", "MEMORY OK", fmt.Sprintf("内存使用率已恢复至 %.1f%%", st.Mem.Percent))
	}

	// 磁盘（/）
	diskPct := 0.0
	diskPath := "/"
	for _, d := range st.Disk {
		if d.Path == "/" {
			diskPct = d.Percent
			diskPath = d.Path
			break
		}
	}
	if diskPct == 0 && len(st.Disk) > 0 {
		diskPct = st.Disk[0].Percent
		diskPath = st.Disk[0].Path
	}
	if diskPct > alertDisk {
		alertOn("disk", "DISK HIGH", fmt.Sprintf("磁盘 %s 使用率 %.1f%% 超过 80%%", diskPath, diskPct))
	} else {
		alertOff("disk", "DISK OK", fmt.Sprintf("磁盘 %s 使用率已恢复至 %.1f%%", diskPath, diskPct))
	}

	// 温度
	if st.Temp.Temp > alertTemp {
		alertOn("temp", "TEMPERATURE HIGH", fmt.Sprintf("温度 %.1f℃ 超过 85℃（%s）", st.Temp.Temp, st.Temp.Zone))
	} else {
		alertOff("temp", "TEMPERATURE OK", fmt.Sprintf("温度已恢复至 %.1f℃", st.Temp.Temp))
	}

	// 容器离线
	for _, c := range st.Docker.Containers {
		key := "container:" + c.Name
		if c.State == "running" {
			alertOff(key, "CONTAINER UP: "+c.Name, fmt.Sprintf("容器 %s 已恢复运行", c.Name))
		} else {
			alertOn(key, "CONTAINER DOWN: "+c.Name, fmt.Sprintf("容器 %s 状态: %s（%s）", c.Name, c.State, c.Status))
		}
	}

	checkSSH()
	checkSMB()
	checkDB()
}

// checkSSH：通过 homelab-agent 的 who -u 会话列表检测连接/断开。
func checkSSH() {
	body, err := helperRaw("/ssh-sessions")
	if err != nil {
		return
	}
	var sessions []struct {
		User  string `json:"user"`
		TTY   string `json:"tty"`
		Host  string `json:"host"`
		Login string `json:"login"`
	}
	if err := json.Unmarshal(body, &sessions); err != nil {
		return
	}
	seen := map[string]bool{}
	for _, s := range sessions {
		if s.User == "" {
			continue
		}
		// 以 用户@来源|登录时间 为会话唯一键，同一分钟内的重复连接合并
		key := s.User + "@" + s.Host + "|" + s.Login
		seen[key] = true
		if !knownSSH[key] {
			knownSSH[key] = true
			if sshInit {
				alertOn("ssh:"+key, "SSH LOGIN", fmt.Sprintf("用户 %s 从 %s 登录（TTY %s）", s.User, s.Host, s.TTY))
			}
		}
	}
	for key := range knownSSH {
		if !seen[key] {
			delete(knownSSH, key)
			alertOff("ssh:"+key, "SSH LOGOUT", "SSH 会话 "+key+" 已断开")
		}
	}
	sshInit = true
}

// checkSMB：通过 smbstatus --json 检测 SMB 登录/登出/新设备。
func checkSMB() {
	body, err := helperRaw("/smb")
	if err != nil {
		return
	}
	var data struct {
		Sessions map[string]struct {
			Username      string `json:"username"`
			Machine       string `json:"machine"`
			RemoteMachine string `json:"remote_machine"`
			Host          string `json:"host"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return
	}
	seen := map[string]bool{}
	for _, s := range data.Sessions {
		if s.Username == "" {
			continue
		}
		src := s.RemoteMachine
		if src == "" {
			src = s.Machine
		}
		key := s.Username + "@" + src
		seen[key] = true
		if !knownSMB[key] {
			knownSMB[key] = true
			isNew := !knownSMBHost[src]
			knownSMBHost[src] = true
			if smbInit {
				tag := ""
				if isNew {
					tag = "（新设备）"
				}
				alertOn("smb:"+key, "SMB LOGIN", fmt.Sprintf("用户 %s 从 %s 登录 SMB%s", s.Username, src, tag))
			}
		}
	}
	for key := range knownSMB {
		if !seen[key] {
			delete(knownSMB, key)
			alertOff("smb:"+key, "SMB LOGOUT", "SMB 会话 "+key+" 已登出")
		}
	}
	smbInit = true
}

// checkDB：MySQL 可达性（失败时触发重连，恢复后推送恢复通知）。
func checkDB() {
	d := getDB()
	if d == nil {
		ensureDB()
		d = getDB()
	}
	if d == nil {
		alertOn("db", "DATABASE DOWN", "MySQL 连接失败（历史写入暂停）")
		return
	}
	if err := d.Ping(); err != nil {
		alertOn("db", "DATABASE DOWN", "MySQL 不可达: "+err.Error())
		if old := setDB(nil); old != nil {
			old.Close()
		}
		ensureDB()
	} else {
		alertOff("db", "DATABASE OK", "MySQL 连接已恢复")
	}
}

// alertsSnapshot 供 /api/alerts 查看当前告警状态。
func alertsSnapshot() map[string]any {
	alertMu.Lock()
	defer alertMu.Unlock()
	out := map[string]any{}
	for k, s := range alertStates {
		out[k] = map[string]any{
			"firing": s.firing,
			"since":  s.since.Format("2006-01-02 15:04:05"),
		}
	}
	return out
}
