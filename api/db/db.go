package db

import (
	"database/sql"
	"errors"
	"os"

	"KProbeAPI/helpers"
	_ "modernc.org/sqlite"
)

const (
	DB_CONNECTION_FAILED  string = "Failed to connect to database"
	DB_QUERY_FAILED       string = "Failed to get value from database"
	DB_SCAN_NEWEST_FAILED string = "Failed to get newest scan from database"
	DB_VERSION_MISMATCH   string = "Database version mismatch"
	RES_OK                string = "OK"
)

// Default for testing. Override in build process using: go build -ldflags "-X KProbeAPI/db.dbPath=/opt/kprobe/db.sqlite"
var dbPath = "../cli/db.sqlite"

// Must match dbVersion in the CLI, which owns the schema and its migrations
const dbVersion = "v2.2"

func getDatabaseConnection() (*sql.DB) {
	if !databaseExist() {
		helpers.PrintError("Database does not exist, run <kprobe db init> first")
		return nil
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		helpers.PrintError("Failed to connect to database")
		return nil
	}

	return db
}

func closeDatabase(db *sql.DB) {
	if db == nil {
		return
	}

	if err := db.Close(); err != nil {
		helpers.PrintError("Failed to close database connection (" + err.Error() + ")")
	}
}

func databaseExist() bool {
	if _, err := os.Stat(dbPath); err == nil {
		return true
	} else if errors.Is(err, os.ErrNotExist) {
		return false
	} else {
		helpers.PrintError("Failed to check database existence (" + err.Error() + ")")
	}

	return false
}

func GetValue(key string) (string, string) {
	db := getDatabaseConnection()
	if db == nil {
		return "", DB_CONNECTION_FAILED
	}
	defer closeDatabase(db)

	var value string
	query := `
	SELECT value
	FROM keys
	WHERE name = ?;`

	err := db.QueryRow(query, key).Scan(&value)
	if err != nil {
		helpers.PrintError("Failed to get value from database (" + err.Error() + ")")
		return "", DB_QUERY_FAILED
	}

	return value, RES_OK
}

func GetScanNewest(scanName string) (helpers.ScanRes, string) {
	db := getDatabaseConnection()
	if db == nil {
		return helpers.ScanRes{}, DB_CONNECTION_FAILED
	}
	defer closeDatabase(db)

	// Checked on every request, so the API recovers on its own once <kprobe db migrate> has run
	var version string
	err := db.QueryRow(`SELECT value FROM keys WHERE name = 'db_version';`).Scan(&version)
	if err != nil {
		helpers.PrintError("Failed to get database version (" + err.Error() + ")")
		return helpers.ScanRes{}, DB_CONNECTION_FAILED
	}
	if version != dbVersion {
		helpers.PrintError("Database version " + version + " does not match " + dbVersion + ", run <kprobe db migrate>")
		return helpers.ScanRes{}, DB_VERSION_MISMATCH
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

	err = db.QueryRow(query, scanName).Scan(&res.Generated, &res.Passed, &errorType, &reason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return helpers.ScanRes{}, DB_SCAN_NEWEST_FAILED
		}
		helpers.PrintError("Failed to get data from database (" + err.Error() + ")")
		return helpers.ScanRes{}, DB_CONNECTION_FAILED
	}

	res.ErrorType = errorType.String
	res.Reason = reason.String

	return res, RES_OK
}
