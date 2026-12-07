// Package multirelay lets croc send one file through several relays at once.
//
// It has two independent parts, both free of croc internals so they can be
// read and tested on their own:
//
//   - relays.go: turns "one relay + N extra relays" into a flat list of data
//     connections ("lanes"). Any number of relays is supported.
//   - scheduler.go: hands out pieces of the file to lanes. A lane that is
//     faster simply asks for work more often, so load balances itself.
package multirelay

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Endpoint is one data connection: a single port on a single relay.
type Endpoint struct {
	// Relay names the relay this lane belongs to, e.g. "10.0.0.5:9009".
	// Lanes with the same Relay value share statistics in reports.
	Relay string
	// Address is the host:port to dial.
	Address string
}

// ParseList splits a comma separated list such as "a:9009, b:9009",
// trimming blanks and dropping empty and repeated items.
func ParseList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// splitHostPort accepts "host", "host:port" or "[v6]:port".
// When no port is given, defPort is returned.
func splitHostPort(addr, defPort string) (host, port string) {
	if h, p, err := net.SplitHostPort(addr); err == nil && p != "" {
		return h, p
	}
	return strings.Trim(addr, "[]"), defPort
}

// DefaultControlPort is the relay port used when an address names no port.
const DefaultControlPort = "9009"

// BuildEndpoints lists every data connection for a transfer.
//
// primary is the relay used for the control channel, written like croc's
// --relay flag ("host" or "host:controlPort"). ports are the data ports that
// relay announced (by default 9010..9013; 9009 itself is only the control port).
//
// Each entry in extras is another relay, written the same way. It is assumed
// to be started like the primary one, so its data ports are the primary data
// ports shifted by the difference between the two control ports. That makes it
// possible to run several relays on one machine for a demo:
//
//	croc relay --ports 9009,9010,9011,9012,9013   (primary, data 9010-9013)
//	croc relay --ports 9109,9110,9111,9112,9113   (extra "127.0.0.1:9109", data 9110-9113)
//
// The primary relay's lanes come first, so with no extras the result is exactly
// what stock croc would open. Sender and receiver must call this with the same
// arguments so that lane number k means the same thing on both sides.
func BuildEndpoints(primary string, extras []string, ports []string) ([]Endpoint, error) {
	if len(ports) == 0 {
		return nil, fmt.Errorf("relay announced no data ports")
	}
	primaryHost, controlPort := splitHostPort(primary, DefaultControlPort)
	primaryLabel := net.JoinHostPort(primaryHost, controlPort)

	var eps []Endpoint
	for _, p := range ports {
		eps = append(eps, Endpoint{Relay: primaryLabel, Address: net.JoinHostPort(primaryHost, p)})
	}
	if len(extras) == 0 {
		return eps, nil
	}

	control, err := strconv.Atoi(controlPort)
	if err != nil {
		return nil, fmt.Errorf("relay port %q is not a number, cannot derive ports for extra relays", controlPort)
	}
	nums := make([]int, len(ports))
	for i, p := range ports {
		if nums[i], err = strconv.Atoi(p); err != nil {
			return nil, fmt.Errorf("data port %q is not a number, cannot derive ports for extra relays", p)
		}
	}

	seen := map[string]bool{primaryLabel: true}
	for _, extra := range extras {
		host, extraControl := splitHostPort(extra, controlPort)
		base, err := strconv.Atoi(extraControl)
		if err != nil {
			return nil, fmt.Errorf("bad relay %q: port %q is not a number", extra, extraControl)
		}
		label := net.JoinHostPort(host, extraControl)
		if seen[label] {
			continue
		}
		seen[label] = true
		for _, n := range nums {
			eps = append(eps, Endpoint{Relay: label, Address: net.JoinHostPort(host, strconv.Itoa(base+n-control))})
		}
	}
	return eps, nil
}
