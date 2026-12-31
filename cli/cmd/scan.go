package cmd

import (
	"strings"
	"sync"

	"KProbeCLI/db"
	"KProbeCLI/helpers"
	"KProbeCLI/utils"
)

func ScanStart(command string) {
	scansSlice := db.GetScans()
	scansMap := make(map[string]bool)

	if len(scansSlice) == 0 {
		helpers.PrintError(true, "No scans found in the database. Add them with <kprobe config replace <path>>")
	}

	for _, scan := range scansSlice {
		scansMap[scan.Name] = false
	}

	if command == "all" {
		for _, scan := range scansSlice {
			scansMap[scan.Name] = true
		}
	} else if strings.HasPrefix(command, "all_except:") {
		excludedNames := strings.Split(strings.TrimPrefix(command, "all_except:"), ",")

		for _, scan := range scansSlice {
			scansMap[scan.Name] = true
		}

		for _, name := range excludedNames {
			if _, exists := scansMap[name]; exists {
				scansMap[name] = false
			} else {
				helpers.PrintWarning("Scan " + name + " not found in the database, skipping")
			}
		}

	} else if strings.HasPrefix(command, "only:") {
		includedNames := strings.Split(strings.TrimPrefix(command, "only:"), ",")

		for k := range scansMap {
			scansMap[k] = false
		}

		for _, name := range includedNames {
			if _, exists := scansMap[name]; exists {
				scansMap[name] = true
			} else {
				helpers.PrintWarning("Scan " + name + " not found in the database, skipping")
			}
		}

	} else {
		helpers.PrintError(true, "Invalid scan type, expected 'all', 'all_except:<names>' or 'only:<names>'")
	}

	scanCount := 0

	for _, scan := range scansSlice {
		if scansMap[scan.Name] {
			scanCount++
		}
	}

	if scanCount == 0 {
		helpers.PrintError(true, "No scans selected for execution")
	}

	helpers.PrintInfo("Running " + helpers.IntToStr(scanCount) + " scan(s)")

	ignoreSsl := ignoreSslErrors()

	scanResults := make(map[string]utils.CheckResult)
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, scan := range scansSlice {
		if !scansMap[scan.Name] {
			continue
		}

		wg.Add(1)

		go func(s helpers.Scan) {
			defer wg.Done()

			helpers.PrintInfo("Starting scan " + s.Name)

			result := runScan(s, ignoreSsl, false)

			helpers.PrintSuccess("Scan " + s.Name + " finished (" + helpers.ResultState(result.Passed, result.Reason) + ")")

			mu.Lock()
			scanResults[s.Name] = result
			mu.Unlock()
		}(scan)
	}

	wg.Wait()

	scanSuccessfull := 0

	for name, result := range scanResults {
		if result.Passed {
			scanSuccessfull++
		}
		db.AddScanRes(name, result.Passed, result.Type, result.Reason)
	}

	if scanSuccessfull == scanCount {
		helpers.PrintSuccess("All " + helpers.IntToStr(scanCount) + " scan(s) finished successfully")
	} else if scanSuccessfull > 0 {
		helpers.PrintWarning("Only " + helpers.IntToStr(scanSuccessfull) + " of " + helpers.IntToStr(scanCount) + " scan(s) succeeded")
	} else {
		helpers.PrintError(true, "All "+helpers.IntToStr(scanCount)+" scan(s) failed")
	}

	helpers.PrintInfo("Deleting old scan results")
	db.DeleteOldScanRes()
	helpers.PrintSuccess("Old scan results deleted")
}

// runScan runs a single scan; verbose prints the details of each step.
func runScan(s helpers.Scan, ignoreSsl bool, verbose bool) utils.CheckResult {
	switch s.Type {
	case "ping":
		return utils.PingAddress(s.Address, s.Timeout, verbose)
	case "http":
		return utils.CheckHTTP(s.Address, s.Timeout, s.StatusCode, s.Variables, s.Expression, ignoreSsl, verbose)
	}

	return utils.Fail(utils.TypeConfig, "Unknown scan type "+s.Type)
}

func ignoreSslErrors() bool {
	return db.GetValue("ignore_ssl_errors") == "true"
}
