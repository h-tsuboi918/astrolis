package topology

import (
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/h-tsuboi918/astrolis/internal/model"
)

func TestLogicalProjection(t *testing.T) {
	f, err := os.Open("../../examples/hybrid-overlapping-nat.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := model.Decode(f)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("サブネットに登録済みまたは先頭ホストの代表IPを設定する", func(t *testing.T) {
		view := Project(doc, "logical", model.Layout{})
		for id, want := range map[string]string{"prefix:app-a": "10.0.10.10", "prefix:app-b": "10.0.20.1"} {
			i := slices.IndexFunc(view.Nodes, func(n Node) bool { return n.ID == id })
			if i < 0 || view.Nodes[i].Data.SampleIP != want {
				t.Errorf("%s の代表IPが %s ではありません", id, want)
			}
		}
	})

	t.Run("ネットワーク機能を経由する直列構成", func(t *testing.T) {
		view := Project(doc, "logical", model.Layout{})
		for _, node := range view.Nodes {
			if node.Type == "attachment" {
				t.Errorf("統合済みの接続点が残っています: %s", node.ID)
			}
		}
		for _, want := range []struct{ id, source, target string }{
			{"attach:vpn-dc", "net:onprem-prod", "fn:dc-fw"},
			{"conn:tokyo-vpn", "fn:dc-fw", "fn:tgw"},
			{"conn:aws-azure-vpn", "fn:tgw", "fn:azure-vpngw"},
			{"attach:vpn-azure", "net:azure-hub", "fn:azure-vpngw"},
			{"attach:nat-aws", "net:aws-prod", "fn:private-nat"},
			{"attach:att-dev", "net:aws-dev", "fn:tgw"},
		} {
			i := slices.IndexFunc(view.Edges, func(edge Edge) bool { return edge.ID == want.id })
			if i < 0 {
				t.Errorf("接続 %s がありません", want.id)
				continue
			}
			edge := view.Edges[i]
			if edge.Source != want.source || edge.Target != want.target {
				t.Errorf("接続 %s の端点が不一致です: %s → %s", edge.ID, edge.Source, edge.Target)
			}
			if edge.ID == "attach:att-dev" && (edge.Data.EdgeKind != "isolated" || !strings.Contains(edge.Label, "rtb-tgw-isolated-dev")) {
				t.Errorf("開発環境の経路分離が表示されていません: %+v", edge)
			}
		}
		lookup := Lookup(doc, netip.MustParseAddr("10.0.1.25"))
		if !slices.ContainsFunc(lookup.Prefixes, func(p PrefixMatch) bool { return slices.Contains(p.MatchedNodeIDs, "fn:dc-fw") }) ||
			!slices.ContainsFunc(lookup.Aliases, func(a Alias) bool { return slices.Contains(a.HighlightNodeIDs, "fn:dc-fw") }) {
			t.Error("IP 検索の結果に東京側のファイアウォールが含まれていません")
		}
	})

	t.Run("複数接続点の境界情報を統合する", func(t *testing.T) {
		merged := *doc
		merged.Spec.Attachments = slices.Clone(doc.Spec.Attachments)
		for i, a := range merged.Spec.Attachments {
			switch a.LogicalKey {
			case "vpn-dc", "nat-aws":
				merged.Spec.Attachments[i].NetworkFunctionRef = "tgw"
			case "vpn-azure":
				merged.Spec.Attachments[i].NetworkFunctionRef = ""
			}
		}
		view := Project(&merged, "logical", model.Layout{})
		i := slices.IndexFunc(view.Nodes, func(n Node) bool { return n.ID == "fn:tgw" })
		if i < 0 {
			t.Fatal("中継ハブがありません")
		}
		d := view.Nodes[i].Data
		if !d.Isolated || d.AssociatedRouteTableKey != "rtb-tgw-isolated-dev" ||
			!slices.Contains(d.PropagatedRouteTableKeys, "rtb-tgw-prod") || !slices.Contains(d.PropagatedRouteTableKeys, "rtb-tgw-isolated-dev") ||
			d.SecurityCompleteness != "incomplete" || d.SecurityPolicyKey != "legacy-fw" || d.NatPolicyKey == "" ||
			!slices.Contains(d.NatModes, "twice_nat") || !slices.Contains(d.NatModes, "dynamic_pool") ||
			!slices.ContainsFunc(d.NatRuleSummaries, func(rule model.NatRule) bool { return rule.LogicalKey == "dc-twice" }) ||
			len(d.RouteAdvertisements) == 0 {
			t.Errorf("中継ハブの境界情報に不足があります: %+v", d)
		}
		if !slices.ContainsFunc(view.Edges, func(edge Edge) bool {
			return edge.ID == "conn:aws-azure-vpn" && edge.Source == "fn:tgw" && edge.Target == "att:vpn-azure"
		}) {
			t.Error("ネットワーク機能を持たない接続点が VPN の端点に使われていません")
		}
	})
}
