package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"KProbeCLI/helpers"

	_ "modernc.org/sqlite"
)

// Default for testing. Override in build process using: go build -ldflags "-X KProbeCLI/db.dbPath=/opt/kprobe/db.sqlite"
var dbPath = "db.sqlite"
const dbVersion = "v2.2"

// migration upgrades the schema from one database version to the next.
type migration struct {
	from    string
	to      string
	queries []string
}

// Migrations are applied in a chain until dbVersion is reached, so a new version only appends one step.
var migrations = []migration{
	{
		from: "v1.1",
		to:   "v2.2",
		queries: []string{
			`ALTER TABLE history ADD COLUMN error_type VARCHAR(32);`,
			`ALTER TABLE history ADD COLUMN reason TEXT;`,
			`INSERT INTO keys (name, value) VALUES ('api_show_reason', 'false') ON CONFLICT(name) DO NOTHING;`,
		},
	},
}

var DB *sql.DB

func connectDatabase() {
	openDatabase()

	version := GetDatabaseVersion()
	if version == dbVersion {
		return
	}

	if CanMigrate(version) {
		helpers.PrintError(true, "Database version "+version+" is outdated, the application was probably upgraded. Run <sudo kprobe db migrate> to upgrade the database.")
	}

	helpers.PrintError(true, "Database version "+version+" is not supported by this application (expected "+dbVersion+"). Run <kprobe db reset> to reinitialize the database.")
}

// openDatabase connects without checking the schema version, which migration needs.
func openDatabase() {
	if !DatabaseExist() {
		helpers.PrintError(true, "Database does not exist, run <kprobe db init> first")
	}

	var err error

	DB, err = sql.Open("sqlite", dbPath)
	if err != nil {
		helpers.PrintError(true, "Failed to connect to database ("+err.Error()+")")
	}
}

func InitDatabase() {
	var err error

	if DatabaseExist() {
		err = os.Remove(dbPath)
		if err != nil {
			helpers.PrintError(true, "Failed to delete database ("+err.Error()+")")
		}
	}

	DB, err = sql.Open("sqlite", dbPath)
	if err != nil {
		helpers.PrintError(true, "Failed to connect to database ("+err.Error()+")")
	}

	createTableQuery := `
	CREATE TABLE keys (
		name VARCHAR(32) PRIMARY KEY,
		value VARCHAR(4096) NOT NULL
	);`

	_, err = DB.Exec(createTableQuery)
	if err != nil {
		helpers.PrintError(true, "Failed to create table ("+err.Error()+")")
	}

	createTableQuery = `
	CREATE TABLE scans (
		name VARCHAR(32) PRIMARY KEY,
		type VARCHAR(4) CHECK(type IN ('ping', 'http')),
		address VARCHAR(256) NOT NULL,
		timeout INTEGER,
		status_code VARCHAR(256),
		variables TEXT,
		expression TEXT
	);`

	_, err = DB.Exec(createTableQuery)
	if err != nil {
		helpers.PrintError(true, "Failed to create table ("+err.Error()+")")
	}

	createTableQuery = `
	CREATE TABLE history (
		scan_name VARCHAR(32) NOT NULL,
		generated DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		passed BOOLEAN NOT NULL,
		error_type VARCHAR(32),
		reason TEXT,
		delete_after DATETIME NOT NULL,
		PRIMARY KEY (scan_name, generated)
	);`

	_, err = DB.Exec(createTableQuery)
	if err != nil {
		helpers.PrintError(true, "Failed to create table ("+err.Error()+")")
	}

	InsertValue("probe_name", "New Probe")
	InsertValue("db_version", dbVersion)
	InsertValue("db_init_time", time.Now().String())

	InsertValue("config_set", "false")
	InsertValue("delete_after", "7")

	InsertValue("api_port", "80")
	InsertValue("editor_endpoint", "true")
	InsertValue("api_show_reason", "false")

	InsertValue("ping_retries", "5")
	InsertValue("ignore_ssl_errors", "false")
	InsertValue("max_http_body_size", "10")
	InsertValue("output_http_info", "false")

	// Set file permissions so both root (API server) and non-root users (CLI) can access the DB
	err = os.Chmod(dbPath, 0666)
	if err != nil {
		helpers.PrintError(true, "Failed to set database permissions ("+err.Error()+")")
	}

	// SQLite also needs write access to the directory for journal/WAL files
	dbDir := filepath.Dir(dbPath)
	err = os.Chmod(dbDir, 0777)
	if err != nil {
		helpers.PrintError(true, "Failed to set database directory permissions ("+err.Error()+")")
	}
}

// CurrentVersion returns the database version this application expects.
func CurrentVersion() string {
	return dbVersion
}

// GetDatabaseVersion returns the schema version stored in the database.
func GetDatabaseVersion() string {
	if DB == nil {
		openDatabase()
	}

	var dbRealVersion string

	query := `
	SELECT value
	FROM keys
	WHERE name = 'db_version';
	`

	err := DB.QueryRow(query).Scan(&dbRealVersion)
	if err != nil {
		helpers.PrintError(true, "Failed to get database version ("+err.Error()+")")
	}

	return dbRealVersion
}

// CanMigrate reports whether a chain of migrations leads from the version to dbVersion.
func CanMigrate(version string) bool {
	for version != dbVersion {
		step, found := findMigration(version)
		if !found {
			return false
		}
		version = step.to
	}

	return true
}

func findMigration(from string) (migration, bool) {
	for _, m := range migrations {
		if m.from == from {
			return m, true
		}
	}

	return migration{}, false
}

// MigrateDatabase upgrades the database to dbVersion and returns the applied steps (e.g. "v1.1 -> v2.2").
// Each step runs in its own transaction, so a failed step leaves the database at the previous version.
func MigrateDatabase() []string {
	if DB == nil {
		openDatabase()
	}

	var applied []string
	version := GetDatabaseVersion()

	for version != dbVersion {
		step, found := findMigration(version)
		if !found {
			helpers.PrintError(true, "No migration available from database version "+version)
		}

		tx, err := DB.Begin()
		if err != nil {
			helpers.PrintError(true, "Failed to start migration ("+err.Error()+")")
		}

		queries := append(append([]string{}, step.queries...), `UPDATE keys SET value = '`+step.to+`' WHERE name = 'db_version';`)
		for _, query := range queries {
			if _, err = tx.Exec(query); err != nil {
				tx.Rollback()
				helpers.PrintError(true, "Migration "+step.from+" -> "+step.to+" failed ("+err.Error()+")")
			}
		}

		if err = tx.Commit(); err != nil {
			helpers.PrintError(true, "Failed to commit migration "+step.from+" -> "+step.to+" ("+err.Error()+")")
		}

		applied = append(applied, step.from+" -> "+step.to)
		version = step.to
	}

	return applied
}



func DatabaseExist() bool {
	if _, err := os.Stat(dbPath); err == nil {
		return true
	} else if errors.Is(err, os.ErrNotExist) {
		return false
	} else {
		helpers.PrintError(true, "Failed to check database existence ("+err.Error()+")")
	}

	return false
}

func GetValue(key string) string {
	if DB == nil {
		connectDatabase()
	}

	var value string

	query := `
	SELECT value
	FROM keys
	WHERE name = ?;
	`

	err := DB.QueryRow(query, key).Scan(&value)
	if err != nil {
		helpers.PrintError(true, "Failed to get data from database ("+err.Error()+")")
	}

	return value
}

func InsertValue(key string, value string) {
	if DB == nil {
		connectDatabase()
	}

	insertQuery := `
	INSERT INTO keys (name, value) 
	VALUES (?, ?) 
	ON CONFLICT(name) 
	DO UPDATE SET value = excluded.value;
	`

	_, err := DB.Exec(insertQuery, key, value)
	if err != nil {
		helpers.PrintError(true, "Failed to insert data into database ("+err.Error()+")")
	}
}

func GetScans() []helpers.Scan {
	if DB == nil {
		connectDatabase()
	}

	var scans []helpers.Scan

	query := `
	SELECT name, type, address, timeout, status_code, variables, expression
	FROM scans;
	`

	rows, err := DB.Query(query)
	if err != nil {
		helpers.PrintError(true, "Failed to get data from database ("+err.Error()+")")
	}
	defer rows.Close()

	for rows.Next() {
		var scan helpers.Scan
		var variablesJSON sql.NullString
		var expression sql.NullString

		err = rows.Scan(&scan.Name, &scan.Type, &scan.Address, &scan.Timeout, &scan.StatusCode, &variablesJSON, &expression)
		if err != nil {
			helpers.PrintError(true, "Failed to scan data from database ("+err.Error()+")")
		}

		if variablesJSON.Valid && variablesJSON.String != "" {
			err = json.Unmarshal([]byte(variablesJSON.String), &scan.Variables)
			if err != nil {
				helpers.PrintError(true, "Failed to parse variables JSON ("+err.Error()+")")
			}
		}

		if expression.Valid {
			scan.Expression = expression.String
		}

		scans = append(scans, scan)
	}

	if err = rows.Err(); err != nil {
		helpers.PrintError(true, "Failed to read data from database ("+err.Error()+")")
	}

	return scans
}

func AddScan(scan helpers.Scan) {
	if DB == nil {
		connectDatabase()
	}

	variablesJSON := ""
	if len(scan.Variables) > 0 {
		jsonBytes, err := json.Marshal(scan.Variables)
		if err != nil {
			helpers.PrintError(true, "Failed to serialize variables ("+err.Error()+")")
		}
		variablesJSON = string(jsonBytes)
	}

	insertQuery := `
	INSERT INTO scans (name, type, address, timeout, status_code, variables, expression) 
	VALUES (?, ?, ?, ?, ?, ?, ?);
	`

	_, err := DB.Exec(insertQuery, scan.Name, scan.Type, scan.Address, scan.Timeout, scan.StatusCode, variablesJSON, scan.Expression)
	if err != nil {
		helpers.PrintError(true, "Failed to insert data into database ("+err.Error()+")")
	}
}

func DeleteScans() {
	if DB == nil {
		connectDatabase()
	}

	deleteQuery := `
	DELETE FROM scans;
	`

	_, err := DB.Exec(deleteQuery)
	if err != nil {
		helpers.PrintError(true, "Failed to delete scans from database ("+err.Error()+")")
	}
}

func GetScanRes(scanName string, start string, end string) []helpers.ScanRes {
	if DB == nil {
		connectDatabase()
	}

	var scanRes []helpers.ScanRes

	query := `
	SELECT generated, passed, error_type, reason
	FROM history
	WHERE scan_name = ? AND generated BETWEEN ? AND ?
	ORDER BY generated ASC;
	`

	rows, err := DB.Query(query, scanName, start, end)
	if err != nil {
		helpers.PrintError(true, "Failed to get data from database ("+err.Error()+")")
	}
	defer rows.Close()

	for rows.Next() {
		var res helpers.ScanRes
		var errorType, reason sql.NullString

		err = rows.Scan(&res.Generated, &res.Passed, &errorType, &reason)
		if err != nil {
			helpers.PrintError(true, "Failed to scan data from database ("+err.Error()+")")
		}

		res.ErrorType = errorType.String
		res.Reason = reason.String
		scanRes = append(scanRes, res)
	}

	if err = rows.Err(); err != nil {
		helpers.PrintError(true, "Failed to read data from database ("+err.Error()+")")
	}

	return scanRes
}

func AddScanRes(scanName string, passed bool, errorType string, reason string) {
	if DB == nil {
		connectDatabase()
	}

	daysToDelete := GetValue("delete_after")

	insertQuery := `
	INSERT INTO history (scan_name, passed, error_type, reason, delete_after) 
	VALUES (?, ?, NULLIF(?, ''), NULLIF(?, ''), datetime('now', '+' || ? || ' days'));
	`

	_, err := DB.Exec(insertQuery, scanName, passed, errorType, reason, daysToDelete)
	if err != nil {
		helpers.PrintError(true, "Failed to insert data into database ("+err.Error()+")")
	}
}

func DeleteOldScanRes() {
	if DB == nil {
		connectDatabase()
	}

	deleteQuery := `
	DELETE FROM history
	WHERE delete_after < datetime('now');
	`

	_, err := DB.Exec(deleteQuery)
	if err != nil {
		helpers.PrintError(true, "Failed to delete old results from database ("+err.Error()+")")
	}
}

func GetScanNewest(scanName string) (helpers.ScanRes, bool) {
	if DB == nil {
		connectDatabase()
	}

	query := `
	SELECT generated, passed, error_type, reason
	FROM history
	WHERE scan_name = ?
	ORDER BY generated DESC
	LIMIT 1;
	`

	var res helpers.ScanRes
	var errorType, reason sql.NullString

	err := DB.QueryRow(query, scanName).Scan(&res.Generated, &res.Passed, &errorType, &reason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return helpers.ScanRes{}, false
		}
		helpers.PrintError(true, "Failed to get data from database ("+err.Error()+")")
	}

	res.ErrorType = errorType.String
	res.Reason = reason.String

	return res, true
}
