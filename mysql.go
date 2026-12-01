package main

import (
	"net/http"
	"strconv"
)

type MySQLTable struct {
	Name      string `json:"name"`
	Rows      int64  `json:"rows"`
	DataSize  int64  `json:"dataSize"`
	IndexSize int64  `json:"indexSize"`
	Engine    string `json:"engine"`
}

type MySQLInfo struct {
	OK        bool         `json:"ok"`
	Error     string       `json:"error,omitempty"`
	Version   string       `json:"version"`
	Database  string       `json:"database"`
	Connected int          `json:"connected"`
	Uptime    int          `json:"uptime"`
	Questions int64        `json:"questions"`
	DbSize    int64        `json:"dbSize"`
	Tables    []MySQLTable `json:"tables"`
}

func statusInt(name string) int64 {
	d := getDB()
	if d == nil {
		return 0
	}
	var k, v string
	if err := d.QueryRow("SHOW GLOBAL STATUS WHERE Variable_name = '"+name+"'").Scan(&k, &v); err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

func queryMySQL() MySQLInfo {
	out := MySQLInfo{OK: false, Tables: []MySQLTable{}}
	d := getDB()
	if d == nil {
		out.Error = "数据库连接未初始化"
		return out
	}
	if err := d.QueryRow("SELECT VERSION()").Scan(&out.Version); err != nil {
		out.Error = err.Error()
		return out
	}
	out.Database = getenvDefault("MYSQL_DB", "homelab")
	out.Connected = int(statusInt("Threads_connected"))
	out.Uptime = int(statusInt("Uptime"))
	out.Questions = statusInt("Questions")

	rows, err := d.Query(`
		SELECT TABLE_NAME, TABLE_ROWS, DATA_LENGTH, INDEX_LENGTH, ENGINE
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var t MySQLTable
			var name, engine string
			var tr, dl, il int64
			if err := rows.Scan(&name, &tr, &dl, &il, &engine); err != nil {
				continue
			}
			t = MySQLTable{Name: name, Rows: tr, DataSize: dl, IndexSize: il, Engine: engine}
			out.DbSize += dl + il
			out.Tables = append(out.Tables, t)
		}
	}
	out.OK = true
	return out
}

func handleMySQL(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, queryMySQL())
}
