package cmd

import (
	"os/exec"
	"runtime"

	"KProbeCLI/db"
	"KProbeCLI/helpers"
	"KProbeCLI/utils"
)

func PingTest(address string, timeout string) {
	count, correct := helpers.StrToInt(timeout)
	if !correct || count < 0 || count > 30000 {
		helpers.PrintError(true, "Invalid timeout value (must be between 0 and 30000 ms)")
	}

	helpers.PrintInfo("Pinging " + address + " with timeout " + timeout + " ms")
	res := utils.PingAddress(address, count, true)
	if res.Passed {
		helpers.PrintSuccess("Ping successful")
	} else {
		helpers.PrintWarning("Ping failed: " + res.Reason)
	}
}

func HttpTest(address string, timeout string) {
	count, correct := helpers.StrToInt(timeout)
	if !correct || count < 0 || count > 30000 {
		helpers.PrintError(true, "Invalid timeout value (must be between 0 and 30000 ms)")
	}

	verbose := db.GetValue("output_http_info") == "true"

	helpers.PrintInfo("Performing HTTP request to " + address + " with timeout " + timeout + " ms")
	res := utils.CheckHTTP(address, count, "", nil, "", ignoreSslErrors(), verbose)
	if res.Passed {
		helpers.PrintSuccess("HTTP request successful")
	} else {
		helpers.PrintWarning("HTTP request failed: " + res.Reason)
	}
}

// ScanTest runs a single configured scan with detailed output, without saving the result.
func ScanTest(scanName string) {
	for _, scan := range db.GetScans() {
		if scan.Name != scanName {
			continue
		}

		helpers.PrintInfo("Running scan " + scan.Name + " (" + scan.Type + " " + scan.Address + ")")
		res := runScan(scan, ignoreSslErrors(), true)
		if res.Passed {
			helpers.PrintSuccess("Scan " + scan.Name + " passed")
		} else {
			helpers.PrintWarning("Scan " + scan.Name + " failed [" + res.Type + "]: " + res.Reason)
		}
		return
	}

	helpers.PrintError(true, "Scan "+scanName+" not found in the database")
}

func ApiTest(testType string) {
	if testType != "service" && testType != "http" {
		helpers.PrintError(true, "Invalid type, expected 'service' or 'http'")
	}

	switch testType {
	case "http":
		apiPort := db.GetValue("api_port")
		HttpTest("http://127.0.0.1:" + apiPort, "5000")

	case "service":
		if runtime.GOOS != "linux" {
			helpers.PrintError(true, "This action is only available on Linux")
		}

		cmd := exec.Command("systemctl", "is-active", "kprobe")
		output, err := cmd.CombinedOutput()

		if string(output) == "active\n" {
			helpers.PrintSuccess("Service is active")
		} else if err != nil {
			helpers.PrintWarning("Service is not active or systemctl failed (" + err.Error() + ")")
		} else {
			helpers.PrintWarning("Service is not active")
		}
	}
}

func ApiRestart() {
	if runtime.GOOS != "linux" {
		helpers.PrintError(true, "This action is only available on Linux")
	}

	cmd := exec.Command("systemctl", "restart", "kprobe")
	output, err := cmd.CombinedOutput()
	if err != nil {
		errMsg := "Failed to restart the service (" + err.Error() + "). Try running the command with sudo."
		if len(output) > 0 {
			errMsg += "\nOutput: " + string(output)
		}
		helpers.PrintError(true, errMsg)
	}

	helpers.PrintSuccess("Service restarted")
}
