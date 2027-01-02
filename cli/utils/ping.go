package utils

import (
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"

	"KProbeCLI/db"
	"KProbeCLI/helpers"

	"github.com/prometheus-community/pro-bing"
)

const maxPingTimeoutMs = 30000

// Maximum packet loss (in percent) that still counts as a successful ping
const maxPacketLoss = 20

// PingAddress pings the address and fails when too many packets are not answered within the timeout.
// With verbose set, the ping statistics are printed.
func PingAddress(address string, timeout int, verbose bool) CheckResult {
	pinger, err := probing.NewPinger(address)
	if err != nil {
		// NewPinger resolves the address, so this is almost always a DNS failure
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			return Fail(TypeDNS, "Failed to resolve host "+address+" ("+dnsErr.Err+")")
		}
		return Fail(TypePing, "Failed to create pinger ("+err.Error()+")")
	}

	countStr := db.GetValue("ping_retries")
	count, correct := helpers.StrToInt(countStr)
	if !correct || count < 1 {
		return Fail(TypeConfig, "Invalid ping_retries value ("+countStr+")")
	}

	// 0 (unlimited) would never finish for an unreachable host
	if timeout <= 0 {
		timeout = maxPingTimeoutMs
	}
	packetTimeout := time.Duration(timeout) * time.Millisecond

	// pinger.SetPrivileged(true)
	pinger.Count = count
	// Last packet is sent after (count - 1) intervals, then it still gets the full packet timeout
	pinger.Timeout = time.Duration(count-1)*pinger.Interval + packetTimeout

	receivedInTime := 0
	receivedLate := 0
	pinger.OnRecv = func(pkt *probing.Packet) {
		if pkt.Rtt <= packetTimeout {
			receivedInTime++
		} else {
			receivedLate++
		}
	}

	err = pinger.Run()
	if err != nil {
		// Unprivileged ICMP sockets are only allowed for groups in net.ipv4.ping_group_range
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			return Fail(TypePing, "Permission denied to send ICMP packets (check net.ipv4.ping_group_range)")
		}
		return Fail(TypePing, "Failed to run ping ("+err.Error()+")")
	}

	packetLoss := float64(count-receivedInTime) / float64(count) * 100

	stats := pinger.Statistics()
	if verbose {
		fmt.Println("\033[1mPing statistics for " + address + "\033[0m")
		fmt.Printf(" -> Sent: %d\n", stats.PacketsSent)
		fmt.Printf(" -> Received: %d\n", stats.PacketsRecv)
		fmt.Printf(" -> Received within timeout: %d of %d (%.2f%% loss)\n", receivedInTime, count, packetLoss)
		fmt.Printf(" -> Min RTT: %s\n", stats.MinRtt)
		fmt.Printf(" -> Max RTT: %s\n", stats.MaxRtt)
		fmt.Printf(" -> Avg RTT: %s\n", stats.AvgRtt)
	}

	if packetLoss >= maxPacketLoss {
		if receivedInTime == 0 && receivedLate == 0 {
			return Fail(TypePacketLoss, fmt.Sprintf("No replies received (%d packets sent)", count))
		}

		reason := fmt.Sprintf("Packet loss %.0f%% (%d of %d replies received within %d ms", packetLoss, receivedInTime, count, timeout)
		if receivedLate > 0 {
			reason += fmt.Sprintf(", %d arrived late", receivedLate)
		}
		return Fail(TypePacketLoss, reason+")")
	}

	return Pass()
}
