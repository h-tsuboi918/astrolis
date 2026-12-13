package topology

import (
	"net/netip"
	"slices"

	"github.com/h-tsuboi918/astrolis/internal/model"
)

type Node struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	ParentID  string         `json:"parentId,omitempty"`
	Position  model.Position `json:"position"`
	Pinned    bool           `json:"pinned"`
	Collapsed bool           `json:"collapsed"`
	Data      NodeData       `json:"data"`
}

type NodeData struct {
	Space
	Label                    string                     `json:"label"`
	LogicalKey               string                     `json:"logicalKey"`
	ResourceID               string                     `json:"resourceId"`
	ResourceKind             string                     `json:"resourceKind"`
	Provider                 string                     `json:"provider,omitempty"`
	CIDRs                    []string                   `json:"cidrs"`
	HasOverlap               bool                       `json:"hasOverlap"`
	OverlapSpaces            []string                   `json:"overlapSpaces"`
	RoutingDomainKey         string                     `json:"routingDomainKey,omitempty"`
	AssociatedRouteTableKey  string                     `json:"associatedRouteTableKey,omitempty"`
	PropagatedRouteTableKeys []string                   `json:"propagatedRouteTableKeys"`
	NatPolicyKey             string                     `json:"natPolicyKey,omitempty"`
	NatModes                 []string                   `json:"natModes"`
	NatRuleSummaries         []model.NatRule            `json:"natRuleSummaries"`
	RouteAdvertisements      []model.RouteAdvertisement `json:"routeAdvertisements"`
	SecurityPolicyKey        string                     `json:"securityPolicyKey,omitempty"`
	SecurityCompleteness     string                     `json:"securityCompleteness,omitempty"`
	Isolated                 bool                       `json:"isolated"`
	SampleIP                 string                     `json:"sampleIp,omitempty"`
}

type Edge struct {
	ID     string   `json:"id"`
	Source string   `json:"source"`
	Target string   `json:"target"`
	Label  string   `json:"label"`
	Data   EdgeData `json:"data"`
}

type EdgeData struct {
	EdgeKind         string `json:"edgeKind"`
	ConnectionKey    string `json:"connectionKey,omitempty"`
	NatSummary       string `json:"natSummary,omitempty"`
	BGPAdvertisement string `json:"bgpAdvertisement,omitempty"`
	Status           string `json:"status,omitempty"`
}

type Summary struct {
	AddressSpaceCount       int `json:"addressSpaceCount"`
	OverlapPairCount        int `json:"overlapPairCount"`
	NatRuleCount            int `json:"natRuleCount"`
	IsolatedAttachmentCount int `json:"isolatedAttachmentCount"`
}

type View struct {
	ViewKind       string   `json:"viewKind"`
	Nodes          []Node   `json:"nodes"`
	Edges          []Edge   `json:"edges"`
	CollapsedNodes []string `json:"collapsedNodes"`
	Summary        Summary  `json:"summary"`
}

type projector struct {
	doc        *model.Snapshot
	view       View
	layout     model.Layout
	ids        map[string]bool
	space      map[string]Space
	overlap    []Overlap
	attachment map[string]NodeData
}

func Project(doc *model.Snapshot, kind string, layout model.Layout) View {
	p := projector{doc: doc, layout: layout, ids: map[string]bool{}, space: spaces(doc), overlap: Overlaps(doc), attachment: map[string]NodeData{}}
	p.view = View{ViewKind: kind, Nodes: []Node{}, Edges: []Edge{}, CollapsedNodes: append([]string{}, layout.CollapsedNodes...)}
	p.view.Summary.AddressSpaceCount = len(doc.Spec.AddressSpaces)
	p.view.Summary.OverlapPairCount = len(p.overlap)
	for _, v := range doc.Spec.NatPolicies {
		p.view.Summary.NatRuleCount += len(v.Rules)
	}
	for _, a := range doc.Spec.Attachments {
		d := p.attachmentData(a)
		p.attachment[a.LogicalKey] = d
		if d.Isolated {
			p.view.Summary.IsolatedAttachmentCount++
		}
	}
	switch kind {
	case "overview":
		p.logical(true)
	case "ipam":
		p.ipam()
	case "routing":
		p.routing()
	case "logical", "trace":
		p.logical(false)
	}
	return p.view
}

func (p *projector) data(collection, key, label, kind string) NodeData {
	if label == "" {
		label = key
	}
	return NodeData{LogicalKey: key, Label: label, ResourceID: p.doc.ResourceID(collection, key), ResourceKind: kind}
}

func (p *projector) node(id, typ, parent string, data NodeData) {
	if !p.ids[parent] {
		parent = ""
	}
	pos, pinned := p.layout.NodePositions[id]
	data.CIDRs = append([]string{}, data.CIDRs...)
	data.OverlapSpaces = append([]string{}, data.OverlapSpaces...)
	data.PropagatedRouteTableKeys = append([]string{}, data.PropagatedRouteTableKeys...)
	data.NatModes = append([]string{}, data.NatModes...)
	data.NatRuleSummaries = append([]model.NatRule{}, data.NatRuleSummaries...)
	data.RouteAdvertisements = append([]model.RouteAdvertisement{}, data.RouteAdvertisements...)
	p.view.Nodes = append(p.view.Nodes, Node{id, typ, parent, pos, pinned, slices.Contains(p.layout.CollapsedNodes, id), data})
	p.ids[id] = true
}

func (p *projector) edge(id, source, target, label string, d EdgeData) {
	if p.ids[source] && p.ids[target] {
		p.view.Edges = append(p.view.Edges, Edge{id, source, target, label, d})
	}
}

func (p *projector) address(d *NodeData, key string, prefixes []model.Prefix) {
	d.Space = p.space[key]
	for _, prefix := range prefixes {
		d.CIDRs = append(d.CIDRs, prefix.CIDR)
		for _, pair := range p.overlap {
			other := ""
			switch prefix.LogicalKey {
			case pair.Left.PrefixKey:
				other = pair.Right.AddressSpaceKey
			case pair.Right.PrefixKey:
				other = pair.Left.AddressSpaceKey
			}
			if other != "" && !slices.Contains(d.OverlapSpaces, other) {
				d.OverlapSpaces = append(d.OverlapSpaces, other)
			}
		}
		cidr, _ := netip.ParsePrefix(prefix.CIDR)
		for _, host := range p.doc.Spec.IPAddresses {
			ip, _ := netip.ParseAddr(host.Address)
			if d.SampleIP == "" && (host.PrefixRef == prefix.LogicalKey || host.AddressSpaceRef == key && cidr.Contains(ip)) {
				d.SampleIP = host.Address
			}
		}
	}
	if d.SampleIP == "" && len(prefixes) != 0 {
		cidr, _ := netip.ParsePrefix(prefixes[0].CIDR)
		if cidr.IsValid() {
			host := cidr.Masked().Addr()
			if cidr.Bits() < cidr.Addr().BitLen()-1 {
				host = host.Next()
			}
			d.SampleIP = host.String()
		}
	}
	d.HasOverlap = len(d.OverlapSpaces) > 0
}

func (p *projector) attachmentData(a model.Attachment) NodeData {
	doc := p.doc
	d := p.data("attachments", a.LogicalKey, a.Name, a.Kind)
	d.RoutingDomainKey = a.RoutingDomainRef
	d.AssociatedRouteTableKey = a.AssociatedRouteTableRef
	d.PropagatedRouteTableKeys = a.PropagateTo
	d.SecurityPolicyKey = a.SecurityPolicyRef
	for _, sec := range doc.Spec.SecurityPolicies {
		if sec.LogicalKey == a.SecurityPolicyRef {
			d.SecurityCompleteness = sec.Completeness
			break
		}
	}
	d.NatPolicyKey = a.OutboundNatPolicyRef
	if d.NatPolicyKey == "" {
		d.NatPolicyKey = a.InboundNatPolicyRef
	}
	for _, policy := range doc.Spec.NatPolicies {
		if policy.LogicalKey != a.OutboundNatPolicyRef && policy.LogicalKey != a.InboundNatPolicyRef {
			continue
		}
		for _, rule := range policy.Rules {
			d.NatRuleSummaries = append(d.NatRuleSummaries, rule)
			if !slices.Contains(d.NatModes, rule.Mode) {
				d.NatModes = append(d.NatModes, rule.Mode)
			}
		}
	}
	for _, adv := range doc.Spec.RouteAdvertisements {
		if adv.ViaAttachmentRef == a.LogicalKey {
			d.RouteAdvertisements = append(d.RouteAdvertisements, adv)
		}
	}
	for _, rt := range doc.Spec.RouteTables {
		if rt.LogicalKey != a.AssociatedRouteTableRef {
			continue
		}
		d.Isolated = rt.Kind == "transit_gateway" && !slices.ContainsFunc(rt.Entries, func(e model.RouteEntry) bool { return e.Active == nil || *e.Active })
		for _, other := range doc.Spec.Attachments {
			if other.LogicalKey != a.LogicalKey && slices.Contains(other.PropagateTo, rt.LogicalKey) {
				d.Isolated = false
			}
		}
		break
	}
	return d
}

func (p *projector) networkNodes(logical bool) {
	for _, n := range p.doc.Spec.Networks {
		p.ids["net:"+n.LogicalKey] = true
	}
	for _, n := range p.doc.Spec.Networks {
		d := p.data("networks", n.LogicalKey, n.Name, n.Kind)
		d.RoutingDomainKey = n.DefaultRoutingDomainRef
		for _, a := range p.doc.Spec.CloudAccounts {
			if a.LogicalKey == n.CloudAccountRef {
				d.Provider = a.Provider
				break
			}
		}
		var prefixes []model.Prefix
		for _, prefix := range p.doc.Spec.Prefixes {
			if slices.Contains(n.PrefixRefs, prefix.LogicalKey) {
				prefixes = append(prefixes, prefix)
			}
		}
		p.address(&d, n.AddressSpaceRef, prefixes)
		parent := "acct:" + n.CloudAccountRef
		if n.ParentNetworkRef != "" {
			parent = "net:" + n.ParentNetworkRef
		}
		p.node("net:"+n.LogicalKey, "networkGroup", parent, d)
	}
	if !logical {
		return
	}
	for _, prefix := range p.doc.Spec.Prefixes {
		if prefix.Role != "subnet" {
			continue
		}
		for _, n := range p.doc.Spec.Networks {
			if n.AddressSpaceRef != prefix.AddressSpaceRef || !slices.Contains(n.PrefixRefs, prefix.ParentRef) && !slices.Contains(n.PrefixRefs, prefix.LogicalKey) {
				continue
			}
			d := p.data("prefixes", prefix.LogicalKey, prefix.CIDR, prefix.Role)
			p.address(&d, prefix.AddressSpaceRef, []model.Prefix{prefix})
			p.node("prefix:"+prefix.LogicalKey, "prefixBlock", "net:"+n.LogicalKey, d)
			break
		}
	}
}

func logicalAttachmentNode(a model.Attachment) string {
	if a.NetworkFunctionRef != "" {
		return "fn:" + a.NetworkFunctionRef
	}
	return "att:" + a.LogicalKey
}

func (d *NodeData) mergeBoundary(a NodeData) {
	for _, mode := range a.NatModes {
		if !slices.Contains(d.NatModes, mode) {
			d.NatModes = append(d.NatModes, mode)
		}
	}
	d.RouteAdvertisements = append(d.RouteAdvertisements, a.RouteAdvertisements...)
	for _, key := range a.PropagatedRouteTableKeys {
		if !slices.Contains(d.PropagatedRouteTableKeys, key) {
			d.PropagatedRouteTableKeys = append(d.PropagatedRouteTableKeys, key)
		}
	}
	// 単一キーの項目には最初の参照を残し、経路分離とルール未収集を優先する。
	if d.NatPolicyKey == "" {
		d.NatPolicyKey = a.NatPolicyKey
	}
	if d.AssociatedRouteTableKey == "" || (a.Isolated && !d.Isolated) {
		d.AssociatedRouteTableKey = a.AssociatedRouteTableKey
	}
	if d.SecurityPolicyKey == "" || (a.SecurityCompleteness == "incomplete" && d.SecurityCompleteness != "incomplete") {
		d.SecurityPolicyKey, d.SecurityCompleteness = a.SecurityPolicyKey, a.SecurityCompleteness
	}
	d.Isolated = d.Isolated || a.Isolated
}

func (p *projector) logical(overview bool) {
	doc := p.doc
	for _, a := range doc.Spec.CloudAccounts {
		d := p.data("cloudAccounts", a.LogicalKey, a.Name, "cloudAccount")
		d.Provider = a.Provider
		p.node("acct:"+a.LogicalKey, "cloudAccount", "", d)
	}
	if !overview {
		p.networkNodes(true)
	}
	for _, f := range doc.Spec.NetworkFunctions {
		d := p.data("networkFunctions", f.LogicalKey, f.Name, f.Kind)
		d.Provider, d.RoutingDomainKey = f.Provider, f.RoutingDomainRef
		if !overview {
			natPolicies := map[string]bool{}
			for _, a := range doc.Spec.Attachments {
				if a.NetworkFunctionRef == f.LogicalKey {
					d.mergeBoundary(p.attachment[a.LogicalKey])
					natPolicies[a.InboundNatPolicyRef] = true
					natPolicies[a.OutboundNatPolicyRef] = true
				}
			}
			for _, policy := range doc.Spec.NatPolicies {
				if natPolicies[policy.LogicalKey] {
					d.NatRuleSummaries = append(d.NatRuleSummaries, policy.Rules...)
				}
			}
		}
		p.node("fn:"+f.LogicalKey, "networkFunction", "acct:"+f.CloudAccountRef, d)
	}
	endpoint := map[string]string{}
	for _, a := range doc.Spec.Attachments {
		id := logicalAttachmentNode(a)
		d := p.attachment[a.LogicalKey]
		if overview {
			id = "fn:" + a.NetworkFunctionRef
			if !p.ids[id] {
				for _, n := range doc.Spec.Networks {
					if n.LogicalKey == a.NetworkRef {
						id = "acct:" + n.CloudAccountRef
						break
					}
				}
			}
		} else {
			edgePrefix, label := "attach:", ""
			if a.NetworkFunctionRef == "" {
				p.node(id, "attachment", "", d)
				edgePrefix = "network:"
			}
			if d.Isolated {
				label = "⊘ 経路分離 (" + d.AssociatedRouteTableKey + ")"
			}
			e := attachmentEdge(d)
			e.Status = a.Status
			p.edge(edgePrefix+a.LogicalKey, "net:"+a.NetworkRef, id, label, e)
		}
		endpoint[a.LogicalKey] = id
	}
	for _, c := range doc.Spec.Connections {
		d := attachmentEdge(p.attachment[c.SourceAttachmentRef])
		target := attachmentEdge(p.attachment[c.TargetAttachmentRef])
		if d.EdgeKind == "normal" {
			d = target
		}
		d.ConnectionKey, d.Status = c.LogicalKey, c.Status
		for _, adv := range doc.Spec.RouteAdvertisements {
			if adv.ViaConnectionRef == c.LogicalKey {
				d.BGPAdvertisement = advertisement(adv)
				if adv.OriginPrefix != adv.AdvertisedPrefix {
					d.EdgeKind = "bgp_translated"
				}
				break
			}
		}
		p.edge("conn:"+c.LogicalKey, endpoint[c.SourceAttachmentRef], endpoint[c.TargetAttachmentRef], c.Name, d)
	}
}

func advertisement(a model.RouteAdvertisement) string {
	return a.OriginPrefix + " → " + a.AdvertisedPrefix
}

func attachmentEdge(d NodeData) EdgeData {
	e := EdgeData{EdgeKind: "normal", NatSummary: d.NatPolicyKey}
	if d.NatPolicyKey != "" {
		e.EdgeKind = "nat"
	}
	if d.SecurityCompleteness == "incomplete" {
		e.EdgeKind = "indeterminate"
	}
	if d.Isolated {
		e.EdgeKind = "isolated"
	}
	return e
}

func (p *projector) ipam() {
	for _, space := range p.doc.Spec.AddressSpaces {
		d := p.data("addressSpaces", space.LogicalKey, space.Name, "addressSpace")
		d.Space = p.space[space.LogicalKey]
		p.node("space:"+space.LogicalKey, "networkGroup", "", d)
	}
	for _, prefix := range p.doc.Spec.Prefixes {
		d := p.data("prefixes", prefix.LogicalKey, prefix.CIDR, prefix.Role)
		p.address(&d, prefix.AddressSpaceRef, []model.Prefix{prefix})
		p.node("prefix:"+prefix.LogicalKey, "prefixBlock", "space:"+prefix.AddressSpaceRef, d)
	}
	for _, prefix := range p.doc.Spec.Prefixes {
		parent := "space:" + prefix.AddressSpaceRef
		if prefix.ParentRef != "" {
			parent = "prefix:" + prefix.ParentRef
		}
		p.edge("hierarchy:"+prefix.LogicalKey, parent, "prefix:"+prefix.LogicalKey, "", EdgeData{EdgeKind: "hierarchy"})
	}
	for _, pair := range p.overlap {
		p.edge("overlap:"+pair.Left.PrefixKey+":"+pair.Right.PrefixKey, "prefix:"+pair.Left.PrefixKey, "prefix:"+pair.Right.PrefixKey, "重複", EdgeData{EdgeKind: "overlap"})
	}
	for _, policy := range p.doc.Spec.NatPolicies {
		for _, r := range policy.Rules {
			if r.Mode != "static_prefix" && r.Mode != "static_host" && r.Mode != "twice_nat" || r.Enabled != nil && !*r.Enabled {
				continue
			}
			for i, m := range mappings(r) {
				source := p.prefixNode(m.fromSpace, m.fromCIDR)
				target := p.prefixNode(m.toSpace, m.toCIDR)
				d := EdgeData{EdgeKind: "nat", NatSummary: policy.LogicalKey}
				side := "src"
				if i == 1 {
					side = "dst"
				}
				p.edge("nat:"+r.LogicalKey+":"+side, source, target, m.fromCIDR+" → "+m.toCIDR, d)
			}
		}
	}
}

func (p *projector) prefixNode(space, cidr string) string {
	if space == "" || cidr == "" {
		return ""
	}
	parsed, _ := netip.ParsePrefix(cidr)
	best := -1
	id := "space:" + space
	for _, candidate := range p.doc.Spec.Prefixes {
		prefix, _ := netip.ParsePrefix(candidate.CIDR)
		if candidate.AddressSpaceRef == space && prefix.Bits() <= parsed.Bits() && prefix.Bits() > best && prefix.Contains(parsed.Masked().Addr()) {
			best, id = prefix.Bits(), "prefix:"+candidate.LogicalKey
		}
	}
	return id
}

func (p *projector) routing() {
	doc := p.doc
	p.networkNodes(false)
	for _, r := range doc.Spec.RoutingDomains {
		p.node("domain:"+r.LogicalKey, "networkGroup", "", p.data("routingDomains", r.LogicalKey, r.Name, "routing_domain"))
	}
	for _, t := range doc.Spec.RouteTables {
		d := p.data("routeTables", t.LogicalKey, t.Name, t.Kind)
		d.RoutingDomainKey = t.RoutingDomainRef
		for _, e := range t.Entries {
			d.CIDRs = append(d.CIDRs, e.Destination)
		}
		p.node("rtb:"+t.LogicalKey, "routeTableNode", "domain:"+t.RoutingDomainRef, d)
	}
	for _, a := range doc.Spec.Attachments {
		d := p.attachment[a.LogicalKey]
		id := "att:" + a.LogicalKey
		p.node(id, "attachment", "", d)
		e := attachmentEdge(d)
		p.edge("network:"+a.LogicalKey, "net:"+a.NetworkRef, id, "", e)
		p.edge("association:"+a.LogicalKey, id, "rtb:"+a.AssociatedRouteTableRef, "関連付け", e)
		for _, key := range a.PropagateTo {
			p.edge("propagation:"+a.LogicalKey+":"+key, id, "rtb:"+key, "経路伝播", e)
		}
	}
	for _, t := range doc.Spec.RouteTables {
		for _, e := range t.Entries {
			p.edge("route:"+t.LogicalKey+":"+e.LogicalKey, "rtb:"+t.LogicalKey, "att:"+e.NextHopAttachmentRef, e.Destination, EdgeData{EdgeKind: "normal", Status: e.Origin})
		}
	}
	for _, adv := range doc.Spec.RouteAdvertisements {
		for _, c := range doc.Spec.Connections {
			if c.LogicalKey != adv.ViaConnectionRef {
				continue
			}
			target := c.TargetAttachmentRef
			if target == adv.ViaAttachmentRef {
				target = c.SourceAttachmentRef
			}
			p.edge("advertisement:"+adv.LogicalKey, "att:"+adv.ViaAttachmentRef, "att:"+target, advertisement(adv), EdgeData{EdgeKind: "bgp_translated", ConnectionKey: c.LogicalKey, BGPAdvertisement: advertisement(adv), Status: adv.Status})
		}
	}
}
