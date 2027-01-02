package utils

// Failure types stored in the history and exposed by the API as error_type.
// They are part of the public API, so existing values must not be renamed.
const (
	TypeTimeout    = "timeout"
	TypeDNS        = "dns"
	TypeConnection = "connection"
	TypeTLS        = "tls"
	TypeRequest    = "request"
	TypeBody       = "body"
	TypeStatusCode = "status_code"
	TypeVariable   = "variable"
	TypeExpression = "expression"
	TypePacketLoss = "packet_loss"
	TypePing       = "ping"
	TypeConfig     = "config"
)

// CheckResult is the outcome of a single scan. Type and Reason are empty when the scan passed.
type CheckResult struct {
	Passed bool
	Type   string
	Reason string
}

// Pass returns a successful result.
func Pass() CheckResult {
	return CheckResult{Passed: true}
}

// Fail returns a failed result with the given failure type and human-readable reason.
func Fail(failType string, reason string) CheckResult {
	return CheckResult{Passed: false, Type: failType, Reason: reason}
}
