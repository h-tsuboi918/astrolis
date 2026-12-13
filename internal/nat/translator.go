package nat

import "net/netip"

// TranslatePrefix は入力プレフィックス内のアドレスを出力プレフィックスに写像する。
func TranslatePrefix(ip netip.Addr, from, to netip.Prefix, preserveHostBits bool) (netip.Addr, bool) {
	if !from.Contains(ip) || from.Addr().BitLen() != to.Addr().BitLen() {
		return netip.Addr{}, false
	}
	base := to.Masked().Addr()
	if !preserveHostBits {
		return base, true
	}
	if from.Bits() != to.Bits() {
		return netip.Addr{}, false
	}

	src := ip.AsSlice()
	dst := base.AsSlice()
	whole := from.Bits() / 8
	if bits := from.Bits() % 8; bits != 0 {
		dst[whole] |= src[whole] & (0xff >> bits)
		whole++
	}
	copy(dst[whole:], src[whole:])
	return netip.AddrFromSlice(dst)
}

// PoolContains は CIDR または両端を含む IP 範囲との一致を調べる。
func PoolContains(ip netip.Addr, prefix netip.Prefix, start, end netip.Addr) bool {
	if prefix.IsValid() {
		return prefix.Contains(ip)
	}
	return ip.IsValid() && ip.BitLen() == start.BitLen() && ip.BitLen() == end.BitLen() &&
		ip.Compare(start) >= 0 && ip.Compare(end) <= 0
}
