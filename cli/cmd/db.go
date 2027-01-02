package cmd

import (
	"bufio"
	"os"
	"strings"

	"KProbeCLI/db"
	"KProbeCLI/helpers"
)

func InitDatabase() {
	if db.DatabaseExist() {
		helpers.PrintError(true, "Database already exists. To reset it, run <kprobe db reset>")
	}

	helpers.PrintQuestion("Do you want to initialize the database? (y/n)")
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)

	if input != "y" && input != "Y" {
		helpers.PrintWarning("Database initialization aborted")
		return
	}

	helpers.PrintInfo("Initializing database")
	db.InitDatabase()
	helpers.PrintSuccess("Database initialized successfully")
	helpers.PrintInfo("Run <sudo kprobe api restart> to apply the changes")
}

func MigrateDatabase() {
	version := db.GetDatabaseVersion()
	if version == db.CurrentVersion() {
		helpers.PrintSuccess("Database is already up to date (" + version + ")")
		return
	}

	if !db.CanMigrate(version) {
		helpers.PrintError(true, "Database version "+version+" cannot be migrated to "+db.CurrentVersion()+". Run <kprobe db reset> to reinitialize the database.")
	}

	helpers.PrintInfo("Migrating database from " + version + " to " + db.CurrentVersion())
	for _, step := range db.MigrateDatabase() {
		helpers.PrintSuccess("Applied migration " + step)
	}
	helpers.PrintSuccess("Database migrated successfully")
}

func ResetDatabase() {
	if !db.DatabaseExist() {
		helpers.PrintError(true, "Database does not exist. Did you mean <kprobe db init>?")
	}

	helpers.PrintQuestion("Do you want to reset the database? \033[0;31mTHIS CANNOT BE UNDONE!\033[0m Type \"DESTROY\" to confirm")
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimSpace(input)

	if input != "DESTROY" {
		helpers.PrintWarning("Database reset aborted")
		return
	}

	helpers.PrintInfo("Resetting database")
	db.InitDatabase()
	helpers.PrintSuccess("Database reset successfully")
	helpers.PrintInfo("Run <sudo kprobe api restart> to apply the changes")
}
