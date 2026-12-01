package main

import (
	"net/http"
	"os"
	"strconv"
	"strings"
)

// deviceEntry 是 ARP 邻居表中的一条设备记录。
// 数据来自 /proc/net/arp（只读、无外部依赖），用于模板化部署的「局域网设备」卡片。
type deviceEntry struct {
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
	Dev   string `json:"dev"`
	State string `json:"state"`
}

// skipDevice 过滤容器网桥、回环与链路本地地址，只保留真实局域网设备。
// 本部署里 172.16.0.0/12 是 Docker 网段，不该出现在设备列表里。
func skipDevice(ip, dev string) bool {
	if strings.HasPrefix(dev, "br-") || strings.HasPrefix(dev, "docker") || strings.HasPrefix(dev, "veth") {
		return true
	}
	if strings.HasPrefix(ip, "127.") || strings.HasPrefix(ip, "169.254.") {
		return true
	}
	parts := strings.Split(ip, ".")
	if len(parts) == 4 && parts[0] == "172" {
		if n, err := strconv.Atoi(parts[1]); err == nil && n >= 16 && n <= 31 {
			return true
		}
	}
	return false
}

// readARPTable 解析 /proc/net/arp：
// IP address       HW type     Flags       HW address            Mask     Device
// 192.168.1.1      0x1         0x2         aa:bb:cc:dd:ee:ff     *        eth0
func readARPTable() []deviceEntry {
	data, err := os.ReadFile("/proc/net/arp")
	if err != nil {
		return []deviceEntry{}
	}
	out := make([]deviceEntry, 0, 32)
	lines := strings.Split(string(data), "\n")
	for _, ln := range lines[1:] {
		fields := strings.Fields(ln)
		if len(fields) < 6 {
			continue
		}
		ip, flags, hwaddr, dev := fields[0], fields[2], fields[3], fields[5]
		if hwaddr == "00:00:00:00:00:00" || flags == "0x0" {
			continue
		}
		if skipDevice(ip, dev) {
			continue
		}
		out = append(out, deviceEntry{IP: ip, MAC: hwaddr, Dev: dev, State: "reachable"})
	}
	return out
}

func handleDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, readARPTable())
}
