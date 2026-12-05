package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// ---------- 历史数据（PostgreSQL 31 天） ----------

// dbDSN 由环境变量构造，避免把数据库密码写进源码：
//   - 优先 DATABASE_DSN：完整 DSN（如 postgres://homelab:pw@127.0.0.1:5432/homelab?sslmode=disable）
//   - 否则用 DB_USER / DB_PASSWORD / DB_HOST / DB_NAME 拼装
var dbDSN = buildDBDSN()

func buildDBDSN() string {
	if dsn := os.Getenv("DATABASE_DSN"); dsn != "" {
		return dsn
	}
	return fmt.Sprintf(
		"postgres://%s:%s@%s/%s?sslmode=disable&connect_timeout=5",
		getenvDefault("DB_USER", "homelab"),
		os.Getenv("DB_PASSWORD"),
		getenvDefault("DB_HOST", "127.0.0.1:5432"),
		getenvDefault("DB_NAME", "homelab"),
	)
}

var (
	dbMu    sync.Mutex
	db      *sql.DB
	dbRetry bool // 后台重连协程进行中（防重入）
)

// getDB 线程安全地取当前连接（可能为 nil）。
func getDB() *sql.DB {
	dbMu.Lock()
	defer dbMu.Unlock()
	return db
}

// setDB 替换连接并返回旧连接（调用方负责关闭）。
func setDB(d *sql.DB) *sql.DB {
	dbMu.Lock()
	old := db
	db = d
	dbMu.Unlock()
	return old
}

// connectDB 尝试建立一次连接（含 Ping），成功则替换全局连接。
func connectDB() error {
	d, err := sql.Open("pgx", dbDSN)
	if err != nil {
		return err
	}
	d.SetMaxOpenConns(4)
	d.SetMaxIdleConns(2)
	d.SetConnMaxLifetime(time.Hour)
	if err := d.Ping(); err != nil {
		d.Close()
		return err
	}
	if old := setDB(d); old != nil {
		old.Close()
	}
	log.Printf("postgres connected (history)")
	return nil
}

// ensureDB 先同步尝试一次；失败则启动后台指数退避重连（5s→10s→20s→40s→60s 封顶）。
// 幂等：后台重连协程已在跑时直接返回（dbRetry 防重入）。
func ensureDB() {
	if err := connectDB(); err == nil {
		return
	}
	dbMu.Lock()
	if dbRetry {
		dbMu.Unlock()
		return
	}
	dbRetry = true
	dbMu.Unlock()
	go func() {
		backoff := 5 * time.Second
		for attempt := 1; ; attempt++ {
			time.Sleep(backoff)
			if err := connectDB(); err == nil {
				dbMu.Lock()
				dbRetry = false
				dbMu.Unlock()
				log.Printf("mysql reconnect OK (attempt %d)", attempt)
				return
			}
			if backoff < 60*time.Second {
				backoff *= 2
				if backoff > 60*time.Second {
					backoff = 60 * time.Second
				}
			}
			log.Printf("mysql reconnect failed (attempt %d), retry in %v", attempt, backoff)
		}
	}()
}

// dbHealthTick 运行中每 30 秒探活一次；连接失效则丢弃并触发重连。
func dbHealthTick() {
	if d := getDB(); d != nil {
		if err := d.Ping(); err != nil {
			log.Printf("mysql lost: %v", err)
			if old := setDB(nil); old != nil {
				old.Close()
			}
			ensureDB()
		}
	} else {
		ensureDB()
	}
}

type probeAgg struct {
	ok, fail int
	lat      float64
}

func historyLoop() {
	ensureDB()
	time.Sleep(3 * time.Second)
	lastAgg := time.Now()
	lastClean := time.Now()
	lastDBHealth := time.Now()
	agg := map[string]*probeAgg{}
	for {
		st := collect()
		writeSample(st)

		probeMu.Lock()
		for id, ps := range probeState {
			if ps == nil {
				continue
			}
			a := agg[id]
			if a == nil {
				a = &probeAgg{}
				agg[id] = a
			}
			if ps.OK {
				a.ok++
			} else {
				a.fail++
			}
			a.lat += ps.Latency
		}
		probeMu.Unlock()

		if time.Since(lastAgg) >= 60*time.Second {
			writeProbeAgg(agg)
			agg = map[string]*probeAgg{}
			lastAgg = time.Now()
		}
		if time.Since(lastClean) >= 24*time.Hour {
			cleanupOld()
			lastClean = time.Now()
		}
		if time.Since(lastDBHealth) >= 30*time.Second {
			dbHealthTick()
			lastDBHealth = time.Now()
		}
		time.Sleep(2 * time.Second)
	}
}

func writeSample(st Stats) {
	d := getDB()
	if d == nil {
		return
	}
	diskPct := 0.0
	for _, dsk := range st.Disk {
		if dsk.Path == "/" {
			diskPct = dsk.Percent
			break
		}
	}
	if diskPct == 0 && len(st.Disk) > 0 {
		diskPct = st.Disk[0].Percent
	}
	_, err := d.Exec(
		"INSERT INTO samples(ts,cpu,mem,disk,load1,load5,load15,temp,rx,tx) VALUES(NOW(),$1,$2,$3,$4,$5,$6,$7,$8,$9)",
		st.CPU.Percent, st.Mem.Percent, diskPct,
		st.Load[0], st.Load[1], st.Load[2],
		st.Temp.Temp, st.Net.RxRate, st.Net.TxRate,
	)
	if err != nil {
		log.Printf("insert sample: %v", err)
	}
}

func writeProbeAgg(agg map[string]*probeAgg) {
	d := getDB()
	if d == nil {
		return
	}
	for id, a := range agg {
		total := a.ok + a.fail
		avg := 0.0
		if total > 0 {
			avg = a.lat / float64(total)
		}
		if _, err := d.Exec(
			"INSERT INTO probe_samples(ts,probe_id,ok_count,fail_count,avg_latency) VALUES(NOW(),$1,$2,$3,$4)",
			id, a.ok, a.fail, avg,
		); err != nil {
			log.Printf("insert probe agg: %v", err)
		}
	}
}

func cleanupOld() {
	d := getDB()
	if d == nil {
		return
	}
	cut := time.Now().AddDate(0, 0, -31).Format("2006-01-02 15:04:05")
	if _, err := d.Exec("DELETE FROM samples WHERE ts < $1", cut); err != nil {
		log.Printf("cleanup samples: %v", err)
	}
	if _, err := d.Exec("DELETE FROM probe_samples WHERE ts < $1", cut); err != nil {
		log.Printf("cleanup probe_samples: %v", err)
	}
}

// ---------- 历史 API ----------

func bucketAndWindow(rg string) (bucket int, from string) {
	now := time.Now()
	switch rg {
	case "1d":
		return 60, now.Add(-24 * time.Hour).Format("2006-01-02 15:04:05")
	case "7d":
		return 300, now.AddDate(0, 0, -7).Format("2006-01-02 15:04:05")
	case "31d":
		return 1800, now.AddDate(0, 0, -31).Format("2006-01-02 15:04:05")
	default: // 1h
		return 10, now.Add(-time.Hour).Format("2006-01-02 15:04:05")
	}
}

type HistPoint struct {
	T      int64   `json:"t"`
	CPU    float64 `json:"cpu"`
	Mem    float64 `json:"mem"`
	Disk   float64 `json:"disk"`
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
	Temp   float64 `json:"temp"`
	Rx     float64 `json:"rx"`
	Tx     float64 `json:"tx"`
}

func handleHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, queryHistory(r.URL.Query().Get("range")))
}

func queryHistory(rg string) []HistPoint {
	out := []HistPoint{}
	d := getDB()
	if d == nil {
		return out
	}
	bucket, from := bucketAndWindow(rg)
	rows, err := d.Query(`
		SELECT MIN(EXTRACT(EPOCH FROM ts)::bigint) t,
		       AVG(cpu), AVG(mem), AVG(disk),
		       AVG(load1), AVG(load5), AVG(load15),
		       AVG(temp), AVG(rx), AVG(tx)
		FROM samples
		WHERE ts >= $1
		GROUP BY FLOOR(EXTRACT(EPOCH FROM ts)::numeric / $2)
		ORDER BY t`, from, bucket)
	if err != nil {
		log.Printf("history query: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p HistPoint
		if err := rows.Scan(&p.T, &p.CPU, &p.Mem, &p.Disk, &p.Load1, &p.Load5, &p.Load15, &p.Temp, &p.Rx, &p.Tx); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

type ProbeHistPoint struct {
	T    int64   `json:"t"`
	Rate float64 `json:"rate"` // 成功率 0-100
	Lat  float64 `json:"lat"`  // 平均延迟 ms
}

type ProbeHistSeries struct {
	ID     string           `json:"id"`
	Name   string           `json:"name"`
	Points []ProbeHistPoint `json:"points"`
}

func handleProbeHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, queryProbeHistory(r.URL.Query().Get("range")))
}

func queryProbeHistory(rg string) []ProbeHistSeries {
	out := []ProbeHistSeries{}
	d := getDB()
	if d == nil {
		return out
	}
	bucket, from := bucketAndWindow(rg)
	if bucket < 60 {
		bucket = 60
	}
	rows, err := d.Query(`
		SELECT probe_id, FLOOR(EXTRACT(EPOCH FROM ts)::numeric / $1)::bigint b,
		       SUM(ok_count), SUM(fail_count), AVG(avg_latency)::float8
		FROM probe_samples
		WHERE ts >= $2
		GROUP BY probe_id, b
		ORDER BY b`, bucket, from)
	if err != nil {
		log.Printf("probe history query: %v", err)
		return out
	}
	defer rows.Close()
	idx := map[string]int{}
	names := map[string]string{}
	for _, t := range probeTargets {
		names[t.ID] = t.Name
	}
	for rows.Next() {
		var id string
		var b int64
		var okc, failc int
		var lat float64
		if err := rows.Scan(&id, &b, &okc, &failc, &lat); err != nil {
			continue
		}
		i, ok := idx[id]
		if !ok {
			i = len(out)
			idx[id] = i
			out = append(out, ProbeHistSeries{ID: id, Name: names[id]})
		}
		total := okc + failc
		rate := 0.0
		if total > 0 {
			rate = float64(okc) * 100 / float64(total)
		}
		out[i].Points = append(out[i].Points, ProbeHistPoint{T: b * int64(bucket), Rate: rate, Lat: lat})
	}
	_ = strings.TrimSpace // 保留 strings 依赖占位
	return out
}

var _ = json.Marshal
