// homelab-agent：宿主机只读命令代理（systemd / ss / smbstatus）
// 监听 /run/homelab-agent.sock，供监控仪表盘容器调用。
package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	sockDir  = "/run/homelab-agent"
	sockPath = sockDir + "/agent.sock"
)

type Service struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
}

type Port struct {
	Proto string `json:"proto"`
	Addr  string `json:"addr"`
	Port  string `json:"port"`
	Proc  string `json:"proc"`
	PID   string `json:"pid"`
}

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return string(out), err
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func services(w http.ResponseWriter, r *http.Request) {
	out, err := run("systemctl", "list-units", "--type=service", "--state=running", "--no-legend", "--no-pager", "--plain")
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	list := []Service{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		list = append(list, Service{Name: fields[0], Active: fields[2], Sub: fields[3], Description: desc})
	}
	writeJSON(w, list)
}

func splitLocal(local string) (string, string) {
	if strings.HasPrefix(local, "[") {
		if i := strings.LastIndex(local, "]:"); i >= 0 {
			return local[1:i], local[i+2:]
		}
		return local, ""
	}
	if i := strings.LastIndex(local, ":"); i >= 0 {
		return local[:i], local[i+1:]
	}
	return local, ""
}

func parseUsers(s string) (proc, pid string) {
	if i := strings.Index(s, "(("); i >= 0 {
		rest := s[i+2:]
		if j := strings.Index(rest, "\""); j >= 0 {
			rest2 := rest[j+1:]
			if k := strings.Index(rest2, "\""); k >= 0 {
				proc = rest2[:k]
			}
		}
	}
	if i := strings.Index(s, "pid="); i >= 0 {
		rest := s[i+4:]
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		pid = rest[:end]
	}
	return
}

func ports(w http.ResponseWriter, r *http.Request) {
	out, err := run("ss", "-Htlnp")
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	list := []Port{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		// LISTEN 0 128 0.0.0.0:22 0.0.0.0:* users:(("sshd",pid=1129,fd=3))
		addr, port := splitLocal(fields[3])
		proc, pid := "", ""
		if len(fields) > 5 {
			proc, pid = parseUsers(strings.Join(fields[5:], " "))
		}
		list = append(list, Port{Proto: fields[0], Addr: addr, Port: port, Proc: proc, PID: pid})
	}
	writeJSON(w, list)
}

func smb(w http.ResponseWriter, r *http.Request) {
	out, err := run("smbstatus", "--json")
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(out))
}

// ---------- 安全审计：UFW / SSH 会话 / SSH 公钥 / Sudo 日志 ----------

type UfwRule struct {
	Num     string `json:"num"`
	To      string `json:"to"`
	Action  string `json:"action"`
	From    string `json:"from"`
	Comment string `json:"comment"`
}

type UfwStatus struct {
	Active  bool      `json:"active"`
	Default string    `json:"default"`
	Rules   []UfwRule `json:"rules"`
}

var ufwRuleRe = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.+?)\s+(ALLOW|DENY|REJECT|LIMIT)(?:\s+(IN|OUT|FWD))?\s+(.+)$`)

func ufw(w http.ResponseWriter, r *http.Request) {
	out, err := run("ufw", "status", "numbered")
	if err != nil {
		// ufw status 在 inactive 时也可能返回 0；若命令不存在则报错
		if _, ok := err.(*exec.ExitError); !ok {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
	}
	st := UfwStatus{Active: strings.Contains(out, "Status: active"), Rules: []UfwRule{}}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") || strings.HasPrefix(trimmed, "To") {
			continue
		}
		if strings.HasPrefix(trimmed, "Status:") {
			st.Default = "" // 默认策略在 ufw status verbose 里，另行获取
			continue
		}
		m := ufwRuleRe.FindStringSubmatch(trimmed)
		if m == nil {
			continue
		}
		comment := ""
		if i := strings.Index(m[5], "#"); i >= 0 {
			comment = strings.TrimSpace(m[5][i+1:])
			m[5] = strings.TrimSpace(m[5][:i])
		}
		action := m[3]
		if m[4] != "" {
			action += " " + m[4]
		}
		st.Rules = append(st.Rules, UfwRule{
			Num: m[1], To: m[2], Action: action, From: strings.TrimSpace(m[5]), Comment: comment,
		})
	}
	// 默认策略从 verbose 读取
	if verbose, err := run("ufw", "status", "verbose"); err == nil {
		for _, line := range strings.Split(verbose, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "Default:") {
				st.Default = strings.TrimPrefix(t, "Default:")
				st.Default = strings.TrimSpace(st.Default)
			}
		}
	}
	writeJSON(w, st)
}

type SshSession struct {
	User  string `json:"user"`
	TTY   string `json:"tty"`
	Login string `json:"login"`
	Idle  string `json:"idle"`
	Host  string `json:"host"`
	PID   string `json:"pid"`
}

func sshSessions(w http.ResponseWriter, r *http.Request) {
	out, err := run("who", "-u")
	if err != nil {
		writeJSON(w, []SshSession{})
		return
	}
	list := []SshSession{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		// who -u 输出：USER TTY TIME IDLE PID (HOST)
		// TIME 形如 "Nov 22 02:16"（月 日 时:分），部分系统为 "2026-11-22 02:16"
		host := ""
		if last := fields[len(fields)-1]; strings.HasPrefix(last, "(") && strings.HasSuffix(last, ")") {
			host = strings.Trim(last, "()")
			fields = fields[:len(fields)-1]
		}
		if len(fields) < 4 {
			continue
		}
		pid := fields[len(fields)-1]
		idle := fields[len(fields)-2]
		login := strings.Join(fields[2:len(fields)-2], " ")
		list = append(list, SshSession{
			User: fields[0], TTY: fields[1], Login: login,
			Idle: idle, PID: pid, Host: host,
		})
	}
	writeJSON(w, list)
}

type SshKey struct {
	User        string `json:"user"`
	File        string `json:"file"`
	Type        string `json:"type"`
	Bits        string `json:"bits"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
}

var keyRe = regexp.MustCompile(`^\s*(\d+)\s+(\S+)\s+(.*?)\s+\(([^)]+)\)\s*$`)

func sshKeys(w http.ResponseWriter, r *http.Request) {
	list := []SshKey{}
	paths := []string{"/root/.ssh/authorized_keys"}
	if homes, err := filepath.Glob("/home/*/.ssh/authorized_keys"); err == nil {
		paths = append(paths, homes...)
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		user := strings.TrimPrefix(filepath.Dir(filepath.Dir(path)), "/home/")
		if user == "/root" || user == "root" {
			user = "root"
		}
		out, err := run("ssh-keygen", "-lf", path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			m := keyRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			list = append(list, SshKey{
				User: user, File: path, Bits: m[1], Fingerprint: m[2], Comment: m[3], Type: m[4],
			})
		}
	}
	writeJSON(w, list)
}

type SudoEntry struct {
	Time    string `json:"time"`
	User    string `json:"user"`
	TTY     string `json:"tty"`
	PWD     string `json:"pwd"`
	Target  string `json:"target"`
	Command string `json:"command"`
}

var sudoRe = regexp.MustCompile(`^(\S+)\s+\S+\s+sudo\[(\d+)\]:\s+(\S+)\s+:\s+(.*)$`)

func sudoLog(w http.ResponseWriter, r *http.Request) {
	out, err := run("journalctl", "-q", "-t", "sudo", "-n", "120", "--no-pager", "-o", "short-iso")
	if err != nil {
		writeJSON(w, []SudoEntry{})
		return
	}
	list := []SudoEntry{}
	for _, line := range strings.Split(out, "\n") {
		m := sudoRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		e := SudoEntry{Time: m[1], User: m[3]}
		rest := m[4]
		for _, part := range strings.Split(rest, " ; ") {
			part = strings.TrimSpace(part)
			switch {
			case strings.HasPrefix(part, "TTY="):
				e.TTY = strings.TrimPrefix(part, "TTY=")
			case strings.HasPrefix(part, "PWD="):
				e.PWD = strings.TrimPrefix(part, "PWD=")
			case strings.HasPrefix(part, "USER="):
				e.Target = strings.TrimPrefix(part, "USER=")
			case strings.HasPrefix(part, "COMMAND="):
				e.Command = strings.TrimPrefix(part, "COMMAND=")
			}
		}
		list = append(list, e)
	}
	// 倒序（最新在前）
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	writeJSON(w, list)
}

// ---------- 定时任务：systemd timers + cron ----------

type Timer struct {
	Unit      string `json:"unit"`
	Activates string `json:"activates"`
	Next      string `json:"next"`
	Left      string `json:"left"`
	Last      string `json:"last"`
	Passed    string `json:"passed"`
}

type CronJob struct {
	File     string `json:"file"`
	Schedule string `json:"schedule"`
	User     string `json:"user"`
	Command  string `json:"command"`
}

type TimersResp struct {
	Timers []Timer   `json:"timers"`
	Crons  []CronJob `json:"crons"`
}

type rawTimer struct {
	Next      int64  `json:"next"`
	Left      int64  `json:"left"`
	Last      int64  `json:"last"`
	Passed    int64  `json:"passed"`
	Unit      string `json:"unit"`
	Activates string `json:"activates"`
}

func fmtUsec(us int64) string {
	if us <= 0 {
		return "-"
	}
	return time.Unix(0, us*1000).Format("2006-01-02 15:04")
}

func fmtDur(us int64) string {
	if us <= 0 {
		return "-"
	}
	d := time.Duration(us) * time.Microsecond
	switch {
	case d < time.Hour:
		return d.Round(time.Second).String()
	case d < 24*time.Hour:
		return d.Round(time.Minute).String()
	default:
		return d.Round(time.Hour).String()
	}
}

func timers(w http.ResponseWriter, r *http.Request) {
	resp := TimersResp{Timers: []Timer{}, Crons: []CronJob{}}
	if out, err := run("systemctl", "list-timers", "--all", "--no-pager", "--output=json"); err == nil {
		var raw []rawTimer
		if json.Unmarshal([]byte(out), &raw) == nil {
			now := time.Now().UnixNano() / 1000
			for _, t := range raw {
				next := t.Next
				if next == 0 {
					next = t.Left
				}
				left := int64(0)
				if next > now {
					left = next - now
				}
				resp.Timers = append(resp.Timers, Timer{
					Unit:      t.Unit,
					Activates: t.Activates,
					Next:      fmtUsec(next),
					Left:      fmtDur(left),
					Last:      fmtUsec(t.Last),
					Passed:    fmtDur(t.Passed),
				})
			}
		}
	}
	if files, err := filepath.Glob("/etc/cron.d/*"); err == nil {
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			base := filepath.Base(f)
			for _, line := range strings.Split(string(data), "\n") {
				t := strings.TrimSpace(line)
				if t == "" || strings.HasPrefix(t, "#") {
					continue
				}
				if !strings.Contains(t, " ") && strings.Contains(t, "=") {
					continue // 变量赋值行
				}
				fields := strings.Fields(t)
				if len(fields) < 7 {
					continue
				}
				resp.Crons = append(resp.Crons, CronJob{
					File:     base,
					Schedule: strings.Join(fields[:5], " "),
					User:     fields[5],
					Command:  strings.Join(fields[6:], " "),
				})
			}
		}
	}
	writeJSON(w, resp)
}

func main() {
	_ = os.MkdirAll(sockDir, 0755)
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		log.Fatal(err)
	}
	_ = os.Chmod(sockPath, 0660)
	_ = os.Chown(sockPath, 0, 1000)

	mux := http.NewServeMux()
	mux.HandleFunc("/services", services)
	mux.HandleFunc("/ports", ports)
	mux.HandleFunc("/smb", smb)
	mux.HandleFunc("/ufw", ufw)
	mux.HandleFunc("/ssh-sessions", sshSessions)
	mux.HandleFunc("/ssh-keys", sshKeys)
	mux.HandleFunc("/sudo-log", sudoLog)
	mux.HandleFunc("/timers", timers)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	log.Printf("homelab-agent listening on %s", sockPath)
	if err := http.Serve(ln, mux); err != nil {
		log.Fatal(err)
	}
}
