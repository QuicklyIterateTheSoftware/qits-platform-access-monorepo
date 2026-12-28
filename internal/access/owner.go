package access

import (
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"strconv"
	"strings"
)

// Trusted says whether root, the person or a service of systemd listens at the
// proxy's address, and not another person of this machine. The agent of a node
// has a user of its own for as long as it runs.
func Trusted(proxy string) bool {
	host, port := Host(proxy)
	ip := net.ParseIP(host).To4()
	number, err := strconv.ParseUint(port, 10, 16)
	if ip == nil || !ip.IsLoopback() || err != nil {
		return false
	}
	table, _ := os.ReadFile("/proc/net/tcp")
	return ownedWell(string(table), ip, uint16(number), os.Getuid())
}

// ownedWell reads the kernel's table: local address, state and user are the
// second, fourth and eighth column.
func ownedWell(table string, ip net.IP, port uint16, me int) bool {
	const listens = "0A"
	found := false
	for _, line := range strings.Split(table, "\n") {
		column := strings.Fields(line)
		if len(column) < 8 || column[3] != listens {
			continue
		}
		address, its, _ := strings.Cut(column[1], ":")
		raw, err := hex.DecodeString(address)
		if number, wrong := strconv.ParseUint(its, 16, 16); err != nil || wrong != nil || len(raw) != 4 || uint16(number) != port {
			continue
		}
		at := make(net.IP, 4) // the kernel prints it as a number of this machine
		binary.NativeEndian.PutUint32(at, binary.BigEndian.Uint32(raw))
		if !at.Equal(ip) && !at.IsUnspecified() {
			continue
		}
		uid, err := strconv.Atoi(column[7])
		// The last are what systemd gives to DynamicUser.
		if err != nil || uid != 0 && uid != me && (uid < 61184 || uid > 65519) {
			return false
		}
		found = true
	}
	return found
}
