package utils

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"KProbeCLI/db"
	"KProbeCLI/helpers"
)

// CheckHTTP requests the URL and evaluates the status code, variables and expression.
// With verbose set, the response and the evaluation steps are printed as they are processed.
func CheckHTTP(url string, timeout int, acceptCodes string, variables []helpers.Variable, expression string, ignoreSslErrors bool, verbose bool) CheckResult {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: ignoreSslErrors},
	}

	client := http.Client{
		Timeout:   time.Duration(timeout) * time.Millisecond,
		Transport: tr,
	}

	resp, err := client.Get(url)
	if err != nil {
		return classifyRequestError(err, timeout)
	}
	defer resp.Body.Close()

	maxBodySizeStr := db.GetValue("max_http_body_size")
	maxBodySizeMB, correct := helpers.StrToInt(maxBodySizeStr)
	if !correct {
		maxBodySizeMB = 10 // Fallback to 10 MB if the value in DB is invalid
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBodySizeMB)*1024*1024))
	if err != nil {
		// The client timeout also covers reading the body
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return Fail(TypeTimeout, "Timed out while reading the response body"+timeoutSuffix(timeout))
		}
		return Fail(TypeBody, "Failed to read the response body ("+err.Error()+")")
	}

	bodyStr := string(body)

	if verbose {
		printHTTPResponse(url, resp.StatusCode, bodyStr)
	}

	if acceptCodes != "" {
		if res := checkStatusCode(resp.StatusCode, acceptCodes); !res.Passed {
			return res
		}
	}

	if len(variables) > 0 && expression != "" {
		values, err := EvaluateVariables(bodyStr, variables)
		if err != nil {
			return Fail(TypeVariable, "Failed to evaluate variables ("+err.Error()+")")
		}

		if verbose {
			printVariables(variables, values)
		}

		result, facts, err := EvaluateExpression(expression, values)
		if err != nil {
			return Fail(TypeExpression, "Failed to evaluate expression ("+err.Error()+")")
		}

		if verbose {
			printExpression(expression, result, facts)
		}

		if !result {
			return Fail(TypeExpression, "Expression failed: "+strings.Join(facts, "; "))
		}
	}

	return Pass()
}

func checkStatusCode(statusCode int, acceptCodes string) CheckResult {
	for _, code := range strings.Split(acceptCodes, ",") {
		codeInt, correct := helpers.StrToInt(strings.TrimSpace(code))
		if !correct {
			return Fail(TypeConfig, "Invalid status code in configuration ("+code+")")
		}

		if statusCode == codeInt {
			return Pass()
		}
	}

	return Fail(TypeStatusCode, fmt.Sprintf("Unexpected status code %d (expected %s)", statusCode, acceptCodes))
}

// classifyRequestError maps a failed request to a failure type. TLS and DNS errors are checked
// before the generic timeout, because their own timeouts are more specific.
func classifyRequestError(err error, timeout int) CheckResult {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsTimeout {
			return Fail(TypeDNS, "DNS lookup timed out for "+dnsErr.Name)
		}
		return Fail(TypeDNS, "Failed to resolve host "+dnsErr.Name+" ("+dnsErr.Err+")")
	}

	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return Fail(TypeTLS, "TLS certificate verification failed ("+certErr.Err.Error()+")")
	}

	var alertErr tls.AlertError
	if errors.As(err, &alertErr) {
		return Fail(TypeTLS, "TLS handshake failed ("+alertErr.Error()+")")
	}

	var recordErr tls.RecordHeaderError
	if errors.As(err, &recordErr) {
		return Fail(TypeTLS, "TLS handshake failed ("+recordErr.Msg+")")
	}

	// net/http replaces the RecordHeaderError of a plain HTTP server with an untyped error, so only the text identifies it
	if strings.Contains(err.Error(), "server gave HTTP response to HTTPS client") {
		return Fail(TypeTLS, "TLS handshake failed (server responded with plain HTTP)")
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return Fail(TypeTimeout, "Request timed out"+timeoutSuffix(timeout))
	}

	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return Fail(TypeConnection, "Connection refused")
	case errors.Is(err, syscall.ECONNRESET):
		return Fail(TypeConnection, "Connection reset by peer")
	case errors.Is(err, syscall.EHOSTUNREACH):
		return Fail(TypeConnection, "Host unreachable")
	case errors.Is(err, syscall.ENETUNREACH):
		return Fail(TypeConnection, "Network unreachable")
	}

	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return Fail(TypeConnection, "Connection failed ("+opErr.Err.Error()+")")
	}

	return Fail(TypeRequest, "Request failed ("+err.Error()+")")
}

func timeoutSuffix(timeout int) string {
	if timeout <= 0 {
		return ""
	}
	return " after " + helpers.IntToStr(timeout) + " ms"
}

func printHTTPResponse(url string, statusCode int, body string) {
	displayBody := body
	truncated := 0
	if len(body) > 100 {
		displayBody = body[:100]
		truncated = len(body) - 100
	}

	fmt.Println("\033[1mHTTP Response from " + url + "\033[0m")
	fmt.Printf(" -> Status Code: %d\n", statusCode)
	fmt.Println(" -> Response Body:")
	fmt.Print("    " + displayBody)
	if truncated > 0 {
		fmt.Printf("... (truncated %d characters)\n", truncated)
	} else {
		fmt.Println()
	}
}

func printVariables(variables []helpers.Variable, values map[string]interface{}) {
	fmt.Println(" -> Variables:")
	for _, v := range variables {
		fmt.Println("    " + v.Name + " = " + formatValue(values[v.Name]))
	}
}

func printExpression(expression string, result bool, facts []string) {
	fmt.Println(" -> Expression: " + expression)
	fmt.Println("    Result: " + strconv.FormatBool(result))
	for _, fact := range facts {
		fmt.Println("    " + fact)
	}
}
