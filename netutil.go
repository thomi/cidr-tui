package main

import "net"

// cloneIP returns a copy of ip so callers can mutate it without affecting the original.
func cloneIP(ip net.IP) net.IP {
	dup := make(net.IP, len(ip))
	copy(dup, ip)
	return dup
}

// incrementIP adds step to ip in place, propagating carry from the least significant byte.
func incrementIP(ip net.IP, step uint) {
	for i := len(ip) - 1; i >= 0; i-- {
		carry := uint(ip[i]) + step
		ip[i] = byte(carry)
		step = carry >> 8
		if step == 0 {
			break
		}
	}
}
