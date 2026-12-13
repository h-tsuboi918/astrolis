package nat

import (
	"net/netip"
	"testing"
)

func TestTranslatePrefix(t *testing.T) {
	for _, tc := range []struct{ from, to, original, alias string }{
		{"10.0.0.0/16", "172.20.0.0/16", "10.0.1.25", "172.20.1.25"},
		{"10.0.0.0/16", "172.16.0.0/16", "10.0.10.10", "172.16.10.10"},
		{"2001:db8:1000::/37", "2001:db8:8000::/37", "2001:db8:11ab::fed", "2001:db8:81ab::fed"},
		{"10.0.1.25/32", "172.20.1.25/32", "10.0.1.25", "172.20.1.25"},
	} {
		from, to := netip.MustParsePrefix(tc.from), netip.MustParsePrefix(tc.to)
		original, alias := netip.MustParseAddr(tc.original), netip.MustParseAddr(tc.alias)
		got, ok := TranslatePrefix(original, from, to, true)
		if !ok || got != alias {
			t.Fatalf("順変換が不一致です (%v, %t)", got, ok)
		}
		got, ok = TranslatePrefix(alias, to, from, true)
		if !ok || got != original {
			t.Fatalf("逆変換が不一致です (%v, %t)", got, ok)
		}
	}
}

func TestPoolContains(t *testing.T) {
	start, end := netip.MustParseAddr("172.21.1.10"), netip.MustParseAddr("172.21.1.30")
	for _, tc := range []struct {
		ip   string
		want bool
	}{{"172.21.1.9", false}, {"172.21.1.10", true}, {"172.21.1.30", true}, {"172.21.1.31", false}, {"::1", false}} {
		if got := PoolContains(netip.MustParseAddr(tc.ip), netip.Prefix{}, start, end); got != tc.want {
			t.Errorf("プール照合 %s = %t、期待値 %t", tc.ip, got, tc.want)
		}
	}
	if !PoolContains(netip.MustParseAddr("2001:db8::ffff"), netip.MustParsePrefix("2001:db8::/64"), netip.Addr{}, netip.Addr{}) {
		t.Error("IPv6 CIDR 内のアドレスが見つかりません")
	}
}
