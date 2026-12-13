package simulation

import (
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/h-tsuboi918/astrolis/internal/model"
)

func TestHybridTrace(t *testing.T) {
	f, err := os.Open("../../examples/hybrid-overlapping-nat.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := model.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, srcSpace, src, dstSpace, dst string
		status, natRule, blocked, unknown  string
		functions, edges                   []string
	}{
		{"旧式ファイアウォールを含む両側 NAT", "onprem-prod", "10.0.1.25", "aws-prod", "10.0.10.10", indeterminate, "dc-twice", "", "att:vpn-dc", []string{"fn:tgw", "fn:dc-fw"}, []string{"attach:vpn-dc", "conn:tokyo-vpn", "attach:att-prod"}},
		{"本番と開発の経路分離", "aws-prod", "10.0.10.10", "aws-dev", "10.0.0.50", unreachable, "", "net:aws-prod", "", nil, nil},
		{"動的 NAT プールとステートフルな復路", "aws-prod", "10.0.10.10", "azure-hub", "10.50.1.10", reachable, "shared-pool", "", "", []string{"fn:tgw", "fn:private-nat", "fn:azure-vpngw"}, []string{"attach:nat-aws", "attach:att-prod", "conn:aws-azure-vpn", "attach:vpn-azure"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := Trace(doc, Request{
				SrcSpaceID: tc.srcSpace, SrcIP: tc.src, SrcPort: 49152, DstSpaceID: tc.dstSpace, DstIP: tc.dst, DstPort: 443, Protocol: "tcp",
			})
			if result.Status != tc.status || result.BlockedAtNodeID != tc.blocked {
				for _, root := range []*Hop{result.ForwardHops.Root, result.ReturnPath.Root} {
					for hop := root; hop != nil; {
						t.Logf("%s %s %s (%s → %s)", hop.NodeID, hop.Status, hop.Reason, hop.State.SrcPrefix, hop.State.DstIP)
						if len(hop.Children) == 0 {
							break
						}
						hop = hop.Children[0]
					}
				}
				t.Fatalf("判定または遮断地点が不一致です (%s、%s): %s", result.Status, result.BlockedAtNodeID, result.Summary)
			}
			if tc.natRule != "" && !hasTranslation(result.ForwardHops.Root, tc.natRule) {
				t.Errorf("ルール %s の NAT 変換がありません", tc.natRule)
			}
			for _, id := range tc.functions {
				if !slices.Contains(result.HighlightNodeIDs, id) {
					t.Errorf("経路上のネットワーク機能 %s がハイライトされていません", id)
				}
			}
			for _, id := range tc.edges {
				if !slices.Contains(result.HighlightEdgeIDs, id) {
					t.Errorf("経路上の接続 %s がハイライトされていません: %v", id, result.HighlightEdgeIDs)
				}
			}
			switch tc.status {
			case indeterminate:
				if len(result.IndeterminateAtNodeIDs) != 1 || result.IndeterminateAtNodeIDs[0] != tc.unknown {
					t.Errorf("情報不足の地点が不一致です: %v", result.IndeterminateAtNodeIDs)
				}
				if result.ResolvedInitialDst == nil || result.ResolvedInitialDst.TranslatedIP != "172.16.10.10" {
					t.Errorf("宛先エイリアスが不一致です: %+v", result.ResolvedInitialDst)
				}
			case reachable:
				if result.ReturnPath.Status != reachable || !result.ReturnPath.Symmetric || !hasTranslation(result.ReturnPath.Root, tc.natRule) {
					t.Errorf("復路の到達または NAT の逆変換を確認できません: %+v", result.ReturnPath)
				}
			}
		})
	}
	t.Run("AWS 本番から東京 DC への逆方向", func(t *testing.T) {
		result := Trace(doc, Request{SrcSpaceID: "aws-prod", SrcIP: "10.0.10.10", SrcPort: 49152,
			DstSpaceID: "onprem-prod", DstIP: "10.0.1.25", DstPort: 443, Protocol: "tcp"})
		if result.Status != indeterminate || result.ReturnPath.Root == nil {
			t.Fatalf("逆方向の判定が不正です (%s): %s", result.Status, result.Summary)
		}
	})
	t.Run("宛先ポート 0 は HTTPS の許可条件に一致しない", func(t *testing.T) {
		result := Trace(doc, Request{SrcSpaceID: "aws-prod", SrcIP: "10.0.10.10", SrcPort: 49152,
			DstSpaceID: "azure-hub", DstIP: "10.50.1.10", DstPort: 0, Protocol: "tcp"})
		if result.Status != unreachable || result.BlockedAtNodeID != "att:nat-aws" ||
			!strings.Contains(result.Summary, "AWS 本番セキュリティグループ") || !strings.Contains(result.Summary, "宛先ポート 0") {
			t.Fatalf("宛先ポート 0 の判定が不正です (%s、%s): %s", result.Status, result.BlockedAtNodeID, result.Summary)
		}
	})

	t.Run("Azure から AWS 本番への遮断理由に経路表と宛先を含める", func(t *testing.T) {
		result := Trace(doc, Request{SrcSpaceID: "azure-hub", SrcIP: "10.50.1.10", SrcPort: 49152,
			DstSpaceID: "aws-prod", DstIP: "10.0.10.10", DstPort: 443, Protocol: "tcp"})
		hop := result.ForwardHops.Root
		if result.Status != unreachable || result.BlockedAtNodeID != "net:azure-hub" || result.Summary != hop.Reason ||
			!strings.Contains(hop.Reason, "Azure 共有サービス経路表") || !strings.Contains(hop.Reason, "10.0.10.10（aws-prod）") {
			t.Fatalf("遮断理由が不一致です (%s、%s): %s", result.Status, result.BlockedAtNodeID, result.Summary)
		}
	})

}

func hasTranslation(hop *Hop, rule string) bool {
	if hop == nil {
		return false
	}
	if hop.NATTranslated && hop.AppliedNATRuleKey == rule {
		return true
	}
	for _, child := range hop.Children {
		if hasTranslation(child, rule) {
			return true
		}
	}
	return false
}

func TestIdentityPrecedesStaticRule(t *testing.T) {
	doc := &model.Snapshot{Spec: model.Spec{NatPolicies: []model.NatPolicy{{
		LogicalKey: "boundary",
		Rules: []model.NatRule{
			{LogicalKey: "static", Priority: 20, Mode: "static_prefix", MatchSrcCIDR: "10.0.0.0/16", TranslateSrcCIDR: "172.20.0.0/16", PreserveHostBits: true},
			{LogicalKey: "exception", Priority: 10, Mode: "identity", MatchDstCIDR: "10.0.0.0/16"},
		},
	}}}}
	e := newEngine(doc)
	req := packet{srcIP: netip.MustParseAddr("10.0.1.25"), dstIP: netip.MustParseAddr("10.0.1.26")}
	if got, key, ok, _ := e.evaluateNAT("boundary", req, position{}); !ok || key != "exception" || got != req {
		t.Fatalf("優先される変換除外ルールを適用できません (%s、%+v)", key, got)
	}
	req.dstIP = netip.MustParseAddr("10.50.1.10")
	if got, key, ok, _ := e.evaluateNAT("boundary", req, position{}); !ok || key != "static" || got.srcIP.String() != "172.20.1.25" {
		t.Fatalf("変換除外の範囲外で静的変換を適用できません (%s、%+v)", key, got)
	}
}
