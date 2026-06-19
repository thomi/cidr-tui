package main

import (
	"fmt"
	"math/big"
	"net"
	"sort"
	"strconv"
	"strings"
)

// CIDRInfo holds parsed details for one network block.
type CIDRInfo struct {
	CIDR        string     // User input or derived CIDR string
	Network     net.IP     // Network address (host bits cleared)
	Broadcast   net.IP     // Last address in the range (IPv4 broadcast; IPv6 range end)
	FirstUsable net.IP     // First assignable host where applicable
	LastUsable  net.IP     // Last assignable host where applicable
	TotalHosts  *big.Int   // 2^(address bits − prefix)
	UsableHosts *big.Int   // Total minus reserved network/broadcast on typical IPv4 subnets
	Prefix      int        // CIDR prefix length (e.g. 24)
	Mask        net.IPMask // Subnet mask
	IsIPv6      bool
}

// HostsDisplay returns a human-friendly string for the usable host count,
// appending a qualifier for very large IPv6 ranges.
func (c *CIDRInfo) HostsDisplay() string {
	s := c.UsableHosts.String()
	if c.IsIPv6 {
		s += " (very large)"
	}
	return s
}

// Row returns CIDRInfo fields as a string slice suitable for CSV export or tabular display.
func (c *CIDRInfo) Row() []string {
	return []string{
		c.CIDR,
		c.Network.String(),
		c.Broadcast.String(),
		c.FirstUsable.String(),
		c.LastUsable.String(),
		c.UsableHosts.String(),
		strconv.Itoa(c.Prefix),
	}
}

// RenderTree returns a simplified text hierarchy for the network block.
func (c *CIDRInfo) RenderTree() string {
	var b strings.Builder
	b.WriteString("Binary Tree View (simplified):\n")
	b.WriteString(fmt.Sprintf("Root: %s/%d\n", c.Network, c.Prefix))
	b.WriteString("├── Network:  " + c.Network.String() + "\n")
	b.WriteString("├── Broadcast:" + c.Broadcast.String() + "\n")
	b.WriteString("└── Usable:   " + c.FirstUsable.String() + " — " + c.LastUsable.String() + "\n")
	return b.String()
}

// parseCIDR parses "addr/prefix" or a bare IP (treated as /32 for IPv4).
// Host counts use big.Int so IPv6 ranges do not overflow fixed-width integers.
func parseCIDR(input string) (*CIDRInfo, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, fmt.Errorf("empty input")
	}

	var ipnet *net.IPNet
	var ip net.IP
	var err error

	if strings.Contains(input, "/") {
		ip, ipnet, err = net.ParseCIDR(input)
	} else {
		ip = net.ParseIP(input)
		if ip == nil {
			return nil, fmt.Errorf("invalid IP address")
		}
		_, ipnet, err = net.ParseCIDR(input + "/32")
	}
	if err != nil {
		return nil, fmt.Errorf("invalid CIDR: %w", err)
	}

	prefix, bits := ipnet.Mask.Size()
	if bits == 0 {
		return nil, fmt.Errorf("non-contiguous subnet mask")
	}
	isIPv6 := ip.To4() == nil

	total := new(big.Int)
	if isIPv6 {
		total.SetBit(total, 128-prefix, 1)
	} else {
		total.SetUint64(1 << uint(32-prefix))
	}

	usable := new(big.Int).Set(total)
	if !isIPv6 && prefix <= 30 {
		usable.Sub(usable, big.NewInt(2))
	}

	broadcast := cloneIP(ipnet.IP)
	for i := range broadcast {
		broadcast[i] |= ^ipnet.Mask[i]
	}

	first := cloneIP(ipnet.IP)
	if !isIPv6 && prefix <= 30 {
		first[len(first)-1]++
	}

	last := cloneIP(broadcast)
	if !isIPv6 && prefix <= 30 {
		last[len(last)-1]--
	}

	return &CIDRInfo{
		CIDR:        input,
		Network:     ipnet.IP,
		Broadcast:   broadcast,
		FirstUsable: first,
		LastUsable:  last,
		TotalHosts:  total,
		UsableHosts: usable,
		Prefix:      prefix,
		Mask:        ipnet.Mask,
		IsIPv6:      isIPv6,
	}, nil
}

// allocateVLSM lays out non-overlapping child subnets inside parent, one per requested prefix.
// Prefixes are sorted ascending so larger subnets (smaller prefix numbers) are allocated first.
func allocateVLSM(parent *CIDRInfo, prefixes []int) ([]CIDRInfo, error) {
	if parent == nil {
		return nil, fmt.Errorf("no parent network")
	}
	if len(prefixes) == 0 {
		return nil, fmt.Errorf("no subnets requested")
	}

	sort.Ints(prefixes)

	_, ipnet, err := net.ParseCIDR(parent.CIDR)
	if err != nil {
		return nil, fmt.Errorf("invalid parent CIDR %q: %w", parent.CIDR, err)
	}
	currentIP := cloneIP(ipnet.IP)

	var allocated []CIDRInfo

	for _, p := range prefixes {
		if p < parent.Prefix {
			return nil, fmt.Errorf("subnet /%d is larger than parent", p)
		}

		cidrStr := fmt.Sprintf("%s/%d", currentIP, p)
		info, err := parseCIDR(cidrStr)
		if err != nil {
			return nil, err
		}
		allocated = append(allocated, *info)

		step := uint(1) << uint(32-p)
		if parent.IsIPv6 {
			step = 1 << 16
		}
		incrementIP(currentIP, step)
	}

	return allocated, nil
}
