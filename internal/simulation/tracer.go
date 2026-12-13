package simulation

import (
	"fmt"
	"net/netip"
	"slices"
	"sort"

	"github.com/h-tsuboi918/astrolis/internal/model"
)

const (
	reachable     = "reachable"
	unreachable   = "unreachable"
	indeterminate = "indeterminate"
	maxHops       = 32
)

type Request struct {
	SrcSpaceID       string `json:"srcSpaceId"`
	SrcIP            string `json:"srcIp"`
	SrcPort          int    `json:"srcPort,omitempty"`
	DstSpaceID       string `json:"dstSpaceId"`
	DstIP            string `json:"dstIp"`
	DstPort          int    `json:"dstPort,omitempty"`
	Protocol         string `json:"protocol"`
	AutoResolveAlias *bool  `json:"autoResolveAlias,omitempty"`
}

type PacketState struct {
	SrcSpaceID      string `json:"srcSpaceId"`
	SrcPrefix       string `json:"srcPrefix"`
	SrcPort         int    `json:"srcPort,omitempty"`
	DstSpaceID      string `json:"dstSpaceId"`
	DstIP           string `json:"dstIp"`
	DstPort         int    `json:"dstPort,omitempty"`
	Protocol        string `json:"protocol"`
	RoutingDomainID string `json:"routingDomainId,omitempty"`
	AttachmentID    string `json:"attachmentId,omitempty"`
	NetworkID       string `json:"networkId,omitempty"`
}

type Hop struct {
	HopIndex                int         `json:"hopIndex"`
	NodeID                  string      `json:"nodeId"`
	NodeLabel               string      `json:"nodeLabel"`
	NodeKind                string      `json:"nodeKind"`
	InputState              PacketState `json:"inputState"`
	State                   PacketState `json:"state"`
	NATTranslated           bool        `json:"natTranslated"`
	TranslationSummary      string      `json:"translationSummary,omitempty"`
	AppliedRouteTableKey    string      `json:"appliedRouteTableKey,omitempty"`
	AppliedRouteDestination string      `json:"appliedRouteDestination,omitempty"`
	AppliedRouteID          string      `json:"appliedRouteId,omitempty"`
	AppliedNATRuleKey       string      `json:"appliedNatRuleKey,omitempty"`
	AppliedNATRuleID        string      `json:"appliedNatRuleId,omitempty"`
	AppliedSecPolicyKey     string      `json:"appliedSecPolicyKey,omitempty"`
	AppliedSecRuleID        string      `json:"appliedSecRuleId,omitempty"`
	SecurityCompleteness    string      `json:"securityCompleteness,omitempty"`
	Status                  string      `json:"status"`
	Reason                  string      `json:"reason"`
	Children                []*Hop      `json:"children"`
}

type InitialDestination struct {
	OriginalSpaceID   string `json:"originalSpaceId"`
	OriginalIP        string `json:"originalIp"`
	TranslatedSpaceID string `json:"translatedSpaceId"`
	TranslatedIP      string `json:"translatedIp"`
	NATRuleKey        string `json:"natRuleKey"`
	Summary           string `json:"summary"`
}

type Hops struct {
	Root *Hop `json:"root"`
}

type ReturnPath struct {
	Status    string `json:"status"`
	Symmetric bool   `json:"symmetric"`
	Summary   string `json:"summary"`
	Root      *Hop   `json:"root,omitempty"`
}

type Result struct {
	Status                 string              `json:"status"`
	Summary                string              `json:"summary"`
	ResolvedInitialDst     *InitialDestination `json:"resolvedInitialDst,omitempty"`
	ForwardHops            Hops                `json:"forwardHops"`
	ReturnPath             ReturnPath          `json:"returnPath"`
	HighlightNodeIDs       []string            `json:"highlightNodeIds"`
	HighlightEdgeIDs       []string            `json:"highlightEdgeIds"`
	BlockedAtNodeID        string              `json:"blockedAtNodeId,omitempty"`
	IndeterminateAtNodeIDs []string            `json:"indeterminateAtNodeIds"`
}

type packet struct {
	srcSpace, dstSpace string
	srcIP, dstIP       netip.Addr
	srcPort, dstPort   int
	protocol           string
}

func (p packet) reverse() packet {
	return packet{p.dstSpace, p.srcSpace, p.dstIP, p.srcIP, p.dstPort, p.srcPort, p.protocol}
}

type position struct {
	network, attachment string
	inbound             bool
}

type session struct {
	attachment, policy, rule string
	before, after            packet
	security                 bool
}

type connection struct {
	key, peer string
}

type engine struct {
	doc              *model.Snapshot
	spaces           map[string]string
	networks         map[string]model.Network
	prefixes         map[string]netip.Prefix
	attachments      map[string]model.Attachment
	tables           map[string]model.RouteTable
	mainTables       map[string]string
	pools            map[string]model.NatPool
	natPolicies      map[string]model.NatPolicy
	securityPolicies map[string]model.SecurityPolicy
	connections      map[string][]connection
	result           Result
}

func newEngine(doc *model.Snapshot) *engine {
	e := &engine{
		doc: doc, spaces: map[string]string{}, networks: map[string]model.Network{}, prefixes: map[string]netip.Prefix{},
		attachments: map[string]model.Attachment{}, tables: map[string]model.RouteTable{}, mainTables: map[string]string{},
		pools: map[string]model.NatPool{}, natPolicies: map[string]model.NatPolicy{},
		securityPolicies: map[string]model.SecurityPolicy{}, connections: map[string][]connection{},
		result: Result{HighlightNodeIDs: []string{}, HighlightEdgeIDs: []string{}, IndeterminateAtNodeIDs: []string{},
			ReturnPath: ReturnPath{Status: indeterminate, Summary: "往路が完了していないため復路を評価できません。"}},
	}
	for _, space := range doc.Spec.AddressSpaces {
		e.spaces[space.LogicalKey] = space.LogicalKey
		e.spaces[doc.ResourceID("addressSpaces", space.LogicalKey)] = space.LogicalKey
	}
	for _, prefix := range doc.Spec.Prefixes {
		e.prefixes[prefix.LogicalKey], _ = netip.ParsePrefix(prefix.CIDR)
	}
	for _, network := range doc.Spec.Networks {
		e.networks[network.LogicalKey] = network
	}
	for _, att := range doc.Spec.Attachments {
		e.attachments[att.LogicalKey] = att
	}
	for _, table := range doc.Spec.RouteTables {
		e.tables[table.LogicalKey] = table
		selected := e.mainTables[table.RoutingDomainRef]
		if selected == "" || (table.Kind == "main" && e.tables[selected].Kind != "main") {
			e.mainTables[table.RoutingDomainRef] = table.LogicalKey
		}
	}
	for _, pool := range doc.Spec.NatPools {
		e.pools[pool.LogicalKey] = pool
	}
	for _, policy := range doc.Spec.NatPolicies {
		policy.Rules = slices.Clone(policy.Rules)
		sort.SliceStable(policy.Rules, func(i, j int) bool { return policy.Rules[i].Priority < policy.Rules[j].Priority })
		e.natPolicies[policy.LogicalKey] = policy
	}
	for _, policy := range doc.Spec.SecurityPolicies {
		policy.Rules = slices.Clone(policy.Rules)
		sort.SliceStable(policy.Rules, func(i, j int) bool { return policy.Rules[i].Priority < policy.Rules[j].Priority })
		e.securityPolicies[policy.LogicalKey] = policy
	}
	for _, conn := range doc.Spec.Connections {
		if conn.Status != "active" {
			continue
		}
		e.connections[conn.SourceAttachmentRef] = append(e.connections[conn.SourceAttachmentRef], connection{conn.LogicalKey, conn.TargetAttachmentRef})
		e.connections[conn.TargetAttachmentRef] = append(e.connections[conn.TargetAttachmentRef], connection{conn.LogicalKey, conn.SourceAttachmentRef})
	}
	return e
}

func (e *engine) networkFor(space string, ip netip.Addr) string {
	key, best := "", -1
	for _, network := range e.doc.Spec.Networks {
		if network.AddressSpaceRef != space {
			continue
		}
		for _, prefix := range network.PrefixRefs {
			cidr := e.prefixes[prefix]
			if cidr.Contains(ip) && cidr.Bits() > best {
				key, best = network.LogicalKey, cidr.Bits()
			}
		}
	}
	return key
}

func Trace(doc *model.Snapshot, req Request) Result {
	e := newEngine(doc)
	src, _ := netip.ParseAddr(req.SrcIP)
	dst, _ := netip.ParseAddr(req.DstIP)
	srcSpace, dstSpace := e.spaces[req.SrcSpaceID], e.spaces[req.DstSpaceID]
	if srcSpace == "" {
		srcSpace = req.SrcSpaceID
	}
	if dstSpace == "" {
		dstSpace = req.DstSpaceID
	}
	p := packet{srcSpace, dstSpace, src, dst, req.SrcPort, req.DstPort, req.Protocol}
	start, end := e.networkFor(p.srcSpace, src), e.networkFor(p.dstSpace, dst)
	if start != "" && end != "" && p.srcSpace != p.dstSpace && (req.AutoResolveAlias == nil || *req.AutoResolveAlias) {
		p = e.resolveAlias(p, start)
	}
	forward := e.walk(p, start, nil, false)
	e.result.ForwardHops.Root = forward.root
	e.result.Status, e.result.Summary = forward.status, forward.reason
	if forward.status != unreachable && forward.arrived {
		back := e.walk(forward.packet.reverse(), forward.end, forward.sessions, true)
		e.result.ReturnPath = ReturnPath{Status: back.status, Summary: back.reason, Symmetric: slices.Equal(forward.boundaries, reversed(back.boundaries)), Root: back.root}
		if back.status == unreachable || (back.status == indeterminate && forward.status == reachable) {
			e.result.Status, e.result.Summary = back.status, "復路の判定: "+back.reason
		} else if e.result.Status == reachable {
			e.result.Summary = "往路と復路の到達を確認しました。"
		}
	}
	for _, hop := range []*Hop{e.result.ForwardHops.Root, e.result.ReturnPath.Root} {
		for hop != nil {
			appendUnique(&e.result.HighlightNodeIDs, hop.NodeID)
			if hop.Status == indeterminate {
				appendUnique(&e.result.IndeterminateAtNodeIDs, hop.NodeID)
			}
			if hop.Status == unreachable {
				e.result.BlockedAtNodeID = hop.NodeID
			}
			if len(hop.Children) == 0 {
				break
			}
			hop = hop.Children[0]
		}
	}
	return e.result
}

func reversed(values []string) []string {
	result := slices.Clone(values)
	slices.Reverse(result)
	return result
}

func appendUnique(values *[]string, value string) {
	if value != "" && !slices.Contains(*values, value) {
		*values = append(*values, value)
	}
}

func (e *engine) state(p packet, at position) PacketState {
	domain := e.networks[at.network].DefaultRoutingDomainRef
	att := e.attachments[at.attachment]
	if att.RoutingDomainRef != "" {
		domain = att.RoutingDomainRef
	} else if at.attachment != "" && domain == "" {
		domain = e.networks[att.NetworkRef].DefaultRoutingDomainRef
	}
	prefix := ""
	if p.srcIP.IsValid() {
		prefix = netip.PrefixFrom(p.srcIP, p.srcIP.BitLen()).String()
	}
	return PacketState{
		SrcSpaceID: e.doc.ResourceID("addressSpaces", p.srcSpace), SrcPrefix: prefix, SrcPort: p.srcPort,
		DstSpaceID: e.doc.ResourceID("addressSpaces", p.dstSpace), DstIP: p.dstIP.String(), DstPort: p.dstPort, Protocol: p.protocol,
		RoutingDomainID: e.doc.ResourceID("routingDomains", domain), AttachmentID: e.doc.ResourceID("attachments", at.attachment),
		NetworkID: e.doc.ResourceID("networks", at.network),
	}
}

type walkResult struct {
	root                *Hop
	status, reason, end string
	arrived             bool
	packet              packet
	sessions            []session
	boundaries          []string
}

func (e *engine) highlightAttachmentEdge(key string) {
	a := e.attachments[key]
	if a.NetworkRef == "" {
		return
	}
	prefix := "network:"
	if a.NetworkFunctionRef != "" {
		prefix = "attach:"
	}
	appendUnique(&e.result.HighlightEdgeIDs, prefix+key)
}

func (e *engine) walk(p packet, start string, prior []session, returning bool) walkResult {
	result := walkResult{}
	remaining := slices.Clone(prior)
	at := position{network: start}
	seen := map[struct {
		at     position
		packet packet
	}]bool{}
	var last *Hop
	var routedAlias netip.Addr
	for i := 0; i < maxHops; i++ {
		before := p
		state := e.state(p, at)
		hop := &Hop{HopIndex: i, InputState: state, State: state, Status: reachable, Reason: "次のホップへ転送します。", Children: []*Hop{}}
		if at.attachment != "" {
			attachment := e.attachments[at.attachment]
			hop.NodeID, hop.NodeKind, hop.NodeLabel = "att:"+at.attachment, "attachment", attachment.Name
			if attachment.NetworkFunctionRef != "" {
				appendUnique(&e.result.HighlightNodeIDs, "fn:"+attachment.NetworkFunctionRef)
			}
		} else if at.network != "" {
			hop.NodeID, hop.NodeKind, hop.NodeLabel = "net:"+at.network, "networkGroup", e.networks[at.network].Name
		}
		if last == nil {
			result.root = hop
		} else {
			last.Children = append(last.Children, hop)
		}
		last = hop

		key := struct {
			at     position
			packet packet
		}{at, p}
		if seen[key] {
			hop.Status, hop.Reason = unreachable, "同じパケット状態に戻る経路ループを検出しました。"
			break
		}
		seen[key] = true
		if at.network == "" && at.attachment == "" {
			hop.Status, hop.Reason = unreachable, "送信元の IP を含むネットワークが見つかりません。"
			break
		}

		if at.attachment != "" {
			a := e.attachments[at.attachment]
			if a.Status != "active" {
				hop.Status, hop.Reason = unreachable, "接続点が有効ではありません。"
				break
			}
			result.boundaries = append(result.boundaries, at.attachment)
			securitySession := false
			if returning && len(remaining) != 0 {
				session := remaining[len(remaining)-1]
				if session.attachment == at.attachment && session.after.reverse() == p {
					p = session.before.reverse()
					securitySession = session.security
					e.describeNAT(hop, session.policy, session.rule, before, p)
					remaining = remaining[:len(remaining)-1]
				}
			}
			allowed, tracked := e.evaluateSecurity(hop, a, p, at.inbound, securitySession)
			if !allowed {
				break
			}

			if !returning || before == p {
				policy := a.OutboundNatPolicyRef
				if at.inbound {
					policy = a.InboundNatPolicyRef
				}
				var rule string
				var translated, reversible bool
				p, rule, translated, reversible = e.evaluateNAT(policy, p, at)
				if at.inbound && rule == "" {
					policy = a.OutboundNatPolicyRef
					p, rule = e.evaluateReverseNAT(policy, p)
					reversible = rule != ""
				}
				e.describeNAT(hop, policy, rule, before, p)
				if rule != "" && !translated {
					hop.Status, hop.Reason = indeterminate, fmt.Sprintf("NAT ルール「%s」で宛先 %s（%s）への通信の変換先を確定できません。", rule, p.dstIP, p.dstSpace)
				}
				if !returning && (tracked || reversible) {
					result.sessions = append(result.sessions, session{a.LogicalKey, policy, rule, before, p, tracked})
				}
			}
			hop.State = e.state(p, at)
			if before.dstIP != p.dstIP && at.network == "" {
				routedAlias = before.dstIP
			}
			if !at.inbound {
				peers := e.connections[at.attachment]
				if len(peers) > 0 {
					appendUnique(&e.result.HighlightEdgeIDs, "conn:"+peers[0].key)
					if before.dstIP != p.dstIP {
						routedAlias = before.dstIP
					}
					at = position{attachment: peers[0].peer, inbound: true}
					continue
				}
				if at.network != "" && a.NetworkRef == at.network && e.tables[a.AssociatedRouteTableRef].LogicalKey == "" {
					next := e.hubAttachment(at.network, p.dstIP)
					if next != "" && next != a.LogicalKey {
						e.highlightAttachmentEdge(next)
						at = position{attachment: next, inbound: true}
						continue
					}
				}
				if a.NetworkRef != "" && at.network != a.NetworkRef {
					e.highlightAttachmentEdge(at.attachment)
					at = position{network: a.NetworkRef}
					continue
				}
			} else if a.AssociatedRouteTableRef == "" && a.NetworkRef != "" {
				e.highlightAttachmentEdge(at.attachment)
				at = position{network: a.NetworkRef}
				continue
			}
		}

		if at.network != "" && at.attachment == "" && e.networkFor(p.dstSpace, p.dstIP) == at.network {
			if returning && len(remaining) > 0 {
				next := remaining[len(remaining)-1].attachment
				if e.attachments[next].NetworkRef != at.network {
					hop.Status, hop.Reason = unreachable, "復路が往路と同じステートフル境界を通過しません。"
					break
				}
				e.highlightAttachmentEdge(next)
				at = position{network: at.network, attachment: next, inbound: true}
				continue
			}
			hop.Reason = "宛先のアドレス空間とネットワークに到達しました。"
			result.arrived, result.end = true, at.network
			break
		}
		if returning && at.network != "" && at.attachment == "" && len(remaining) > 0 {
			next := remaining[len(remaining)-1]
			if next.after.reverse() == p && e.attachments[next.attachment].NetworkRef == at.network &&
				len(e.connections[next.attachment]) == 0 {
				e.highlightAttachmentEdge(next.attachment)
				at = position{network: at.network, attachment: next.attachment, inbound: true}
				continue
			}
		}

		table := e.tableFor(at)
		route, ok := chooseRoute(table, p.dstIP)
		if !ok && routedAlias.IsValid() {
			route, ok = chooseRoute(table, routedAlias)
		}
		routedAlias = netip.Addr{}
		hop.AppliedRouteTableKey = table.LogicalKey
		if !ok {
			hop.Status = unreachable
			if table.LogicalKey == "" {
				hop.Reason = fmt.Sprintf("宛先 %s（%s）への経路を検索する経路表がありません。", p.dstIP, p.dstSpace)
			} else {
				hop.Reason = fmt.Sprintf("経路表「%s」に宛先 %s（%s）と一致する有効な経路がありません。", table.Name, p.dstIP, p.dstSpace)
			}
			break
		}
		hop.AppliedRouteDestination = route.Destination
		hop.AppliedRouteID = e.doc.ResourceID("routeEntries", table.LogicalKey+"/"+route.LogicalKey)
		next := e.nextAttachment(at, route)
		if next == "" {
			switch route.NextHopKind {
			case "blackhole":
				hop.Status, hop.Reason = unreachable, fmt.Sprintf("経路表「%s」で宛先 %s（%s）に一致した経路 %s はブラックホールです。", table.Name, p.dstIP, p.dstSpace, route.Destination)
			case "local":
				hop.Status, hop.Reason = unreachable, "宛先は現在のアドレス空間のローカルネットワークにありません。"
			default:
				hop.Status, hop.Reason = indeterminate, "次ホップのトポロジー情報がありません。"
			}
			break
		}
		if at.network != "" {
			e.highlightAttachmentEdge(next)
		}
		if at.attachment == "" && e.attachments[next].NetworkRef == at.network &&
			e.attachments[next].AssociatedRouteTableRef != "" && len(e.connections[next]) == 0 {
			at = position{attachment: next, inbound: true}
		} else {
			at = position{network: at.network, attachment: next}
		}
	}
	result.packet = p
	if !result.arrived && last.Status == reachable {
		last.Status, last.Reason = unreachable, "経路が最大 32 ホップを超えました。"
	}
	result.status, result.reason = last.Status, last.Reason
	if result.status != unreachable {
		for hop := result.root; hop != nil; {
			if hop.Status == indeterminate {
				result.status, result.reason = indeterminate, hop.Reason
				break
			}
			if len(hop.Children) == 0 {
				break
			}
			hop = hop.Children[0]
		}
	}
	return result
}

func (e *engine) tableFor(at position) model.RouteTable {
	att := e.attachments[at.attachment]
	table := att.AssociatedRouteTableRef
	if table == "" {
		domain := att.RoutingDomainRef
		if domain == "" {
			domain = e.networks[at.network].DefaultRoutingDomainRef
		}
		table = e.mainTables[domain]
	}
	return e.tables[table]
}

func chooseRoute(table model.RouteTable, ip netip.Addr) (model.RouteEntry, bool) {
	var best model.RouteEntry
	bits := -1
	for _, route := range table.Entries {
		if route.Active != nil && !*route.Active {
			continue
		}
		prefix, _ := netip.ParsePrefix(route.Destination)
		if !prefix.Contains(ip) {
			continue
		}
		if prefix.Bits() > bits || (prefix.Bits() == bits && preferred(route, best)) {
			best, bits = route, prefix.Bits()
		}
	}
	return best, bits >= 0
}

func preferred(a, b model.RouteEntry) bool {
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	if a.AdminDistance != b.AdminDistance {
		return a.AdminDistance < b.AdminDistance
	}
	return a.Metric < b.Metric
}

func (e *engine) hubAttachment(network string, dst netip.Addr) string {
	for _, att := range e.doc.Spec.Attachments {
		if att.NetworkRef == network && att.AssociatedRouteTableRef != "" && att.Status == "active" {
			if _, ok := chooseRoute(e.tables[att.AssociatedRouteTableRef], dst); ok {
				return att.LogicalKey
			}
		}
	}
	return ""
}

func (e *engine) nextAttachment(at position, route model.RouteEntry) string {
	switch route.NextHopKind {
	case "attachment":
		return route.NextHopAttachmentRef
	case "network_function":
		for _, a := range e.doc.Spec.Attachments {
			if a.NetworkFunctionRef == route.NextHopFunctionRef && a.LogicalKey != at.attachment && a.Status == "active" {
				return a.LogicalKey
			}
		}
	case "connection":
		for _, c := range e.doc.Spec.Connections {
			if c.LogicalKey != route.NextHopConnectionRef || c.Status != "active" {
				continue
			}
			a, b := e.attachments[c.SourceAttachmentRef], e.attachments[c.TargetAttachmentRef]
			if a.NetworkRef == at.network && at.network != "" || a.RoutingDomainRef == e.attachments[at.attachment].RoutingDomainRef && at.attachment != "" {
				return a.LogicalKey
			}
			return b.LogicalKey
		}
	}
	return ""
}

func (e *engine) describeNAT(hop *Hop, policy, rule string, before, after packet) {
	if rule == "" {
		return
	}
	hop.AppliedNATRuleKey = rule
	hop.AppliedNATRuleID = e.doc.ResourceID("natRules", policy+"/"+rule)
	hop.NATTranslated = before != after
	if hop.NATTranslated {
		hop.TranslationSummary = fmt.Sprintf("送信元 %s → %s、宛先 %s → %s", before.srcIP, after.srcIP, before.dstIP, after.dstIP)
	}
}
