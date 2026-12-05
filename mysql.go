package main

import (
	"net/http"
)

// /api/mysql：数据库统计页（PostgreSQL 版）。
// 字段名沿用原 MySQL 页面（前端 JS 无需改动），内容来自 PG 系统视图。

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

func queryMySQL() MySQLInfo {
	out := MySQLInfo{OK: false, Tables: []MySQLTable{}}
	d := getDB()
	if d == nil {
		out.Error = "数据库连接未初始化"
		return out
	}
	if err := d.QueryRow("SELECT version()").Scan(&out.Version); err != nil {
		out.Error = err.Error()
		return out
	}
	out.Database = getenvDefault("DB_NAME", "homelab")

	var connected int
	if err := d.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()").Scan(&connected); err == nil {
		out.Connected = connected
	}

	var uptime int64
	if err := d.QueryRow("SELECT EXTRACT(EPOCH FROM (now() - pg_postmaster_start_time()))::bigint").Scan(&uptime); err == nil {
		out.Uptime = int(uptime)
	}

	var xacts int64
	if err := d.QueryRow("SELECT COALESCE(SUM(xact_commit + xact_rollback),0)::bigint FROM pg_stat_database WHERE datname = current_database()").Scan(&xacts); err == nil {
		out.Questions = xacts
	}

	var dbsize int64
	if err := d.QueryRow("SELECT pg_database_size(current_database())").Scan(&dbsize); err == nil {
		out.DbSize = dbsize
	}

	rows, err := d.Query(`
		SELECT c.relname, COALESCE(s.n_live_tup,0),
		       COALESCE(pg_total_relation_size(c.oid),0) - COALESCE(pg_indexes_size(c.oid),0),
		       COALESCE(pg_indexes_size(c.oid),0), ''
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_stat_user_tables s ON s.relid = c.oid
		WHERE n.nspname = current_schema() AND c.relkind = 'r'
		ORDER BY c.relname`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var name, engine string
			var tr, dl, il int64
			if err := rows.Scan(&name, &tr, &dl, &il, &engine); err != nil {
				continue
			}
			out.Tables = append(out.Tables, MySQLTable{Name: name, Rows: tr, DataSize: dl, IndexSize: il, Engine: engine})
		}
	}
	out.OK = true
	return out
}

func handleMySQL(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, queryMySQL())
}
