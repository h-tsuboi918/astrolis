package simulation

import (
	"fmt"
	"net/netip"

	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/nat"
)

func endpointMatches(space string, ip netip.Addr, wantedSpace, cidr string) bool {
	if wantedSpace != "" && space != wantedSpace {
		return false
	}
	prefix, _ := netip.ParsePrefix(cidr)
	return cidr == "" || prefix.Contains(ip)
}

func portMatches(port int, r *model.PortRange) bool {
	return r == nil || (port >= r.From && port <= r.To)
}

func protocolMatches(value, wanted string) bool {
	return wanted == "" || wanted == "any" || value == wanted
}

func (e *engine) evaluateSecurity(h *Hop, a model.Attachment, p packet, inbound, established bool) (allowed, stateful bool) {
	policy, ok := e.securityPolicies[a.SecurityPolicyRef]
	if !ok {
		return true, false
	}
	h.AppliedSecPolicyKey = policy.LogicalKey
	h.SecurityCompleteness = policy.Completeness
	if policy.Completeness != "complete" {
		h.Status, h.Reason = indeterminate, fmt.Sprintf("セキュリティポリシー「%s」のルール収集が完了していません。", policy.Name)
	}
	if established {
		if h.Status != indeterminate {
			h.Reason = "往路で確認したステートフル許可を適用しました。"
		}
		return true, false
	}

	direction, defaultAction := "outbound", policy.DefaultOutboundAction
	if inbound {
		direction, defaultAction = "inbound", policy.DefaultInboundAction
	}
	for _, rule := range policy.Rules {
		if (rule.Direction != direction && rule.Direction != "both") ||
			!protocolMatches(p.protocol, rule.Protocol) ||
			!endpointMatches(p.srcSpace, p.srcIP, rule.SrcSpaceRef, rule.SrcCIDR) ||
			!endpointMatches(p.dstSpace, p.dstIP, rule.DstSpaceRef, rule.DstCIDR) ||
			!portMatches(p.srcPort, rule.SrcPorts) || !portMatches(p.dstPort, rule.DstPorts) {
			continue
		}
		h.AppliedSecRuleID = e.doc.ResourceID("securityRules", policy.LogicalKey+"/"+rule.LogicalKey)
		switch rule.Action {
		case "deny":
			h.Status, h.Reason = unreachable, fmt.Sprintf("セキュリティポリシー「%s」のルール「%s」が宛先 %s（%s）への通信を拒否しました。", policy.Name, rule.LogicalKey, p.dstIP, p.dstSpace)
			return false, false
		case "allow":
			return true, rule.Stateful
		}
	}
	if policy.Completeness == "complete" && len(policy.Rules) != 0 && defaultAction == "deny" {
		h.Status, h.Reason = unreachable, fmt.Sprintf("宛先 %s（%s）への通信（%s、宛先ポート %d）はセキュリティポリシー「%s」の許可ルールに一致せず、%sの既定ルールで拒否されました。",
			p.dstIP, p.dstSpace, p.protocol, p.dstPort, policy.Name, map[bool]string{true: "受信", false: "送信"}[inbound])
		return false, false
	}
	if defaultAction == "unknown" {
		h.Status, h.Reason = indeterminate, fmt.Sprintf("セキュリティポリシー「%s」の既定の動作を確認できません。", policy.Name)
	}
	return true, false
}

func natMatches(rule model.NatRule, p packet) bool {
	return (rule.Enabled == nil || *rule.Enabled) &&
		protocolMatches(p.protocol, rule.MatchProtocol) &&
		endpointMatches(p.srcSpace, p.srcIP, rule.MatchSrcSpaceRef, rule.MatchSrcCIDR) &&
		endpointMatches(p.dstSpace, p.dstIP, rule.MatchDstSpaceRef, rule.MatchDstCIDR) &&
		portMatches(p.srcPort, rule.MatchSrcPorts) && portMatches(p.dstPort, rule.MatchDstPorts)
}

func (e *engine) evaluateNAT(policy string, p packet, at position) (packet, string, bool, bool) {
	for _, rule := range e.natPolicies[policy].Rules {
		if !natMatches(rule, p) || !matchNATNextHop(rule.MatchNextHop, e.attachments[at.attachment]) {
			continue
		}
		if rule.Mode == "identity" {
			return p, rule.LogicalKey, true, false
		}
		next := p
		var ok bool
		next.srcSpace, next.srcIP, next.srcPort, ok = e.rewriteEndpoint(p.srcSpace, p.srcIP, p.srcPort,
			rule.MatchSrcCIDR, rule.TranslateSrcSpaceRef, rule.TranslateSrcCIDR, rule.TranslateSrcPoolRef,
			rule.MatchSrcPorts, rule.TranslateSrcPorts, rule.PreserveHostBits)
		if !ok {
			return p, rule.LogicalKey, false, false
		}
		next.dstSpace, next.dstIP, next.dstPort, ok = e.rewriteEndpoint(p.dstSpace, p.dstIP, p.dstPort,
			rule.MatchDstCIDR, rule.TranslateDstSpaceRef, rule.TranslateDstCIDR, rule.TranslateDstPoolRef,
			rule.MatchDstPorts, rule.TranslateDstPorts, rule.PreserveHostBits)
		if !ok {
			return p, rule.LogicalKey, false, false
		}
		return next, rule.LogicalKey, true, next != p && (rule.Reversible || rule.Stateful || rule.Mode == "dynamic_pool" || rule.Mode == "masquerade")
	}
	return p, "", true, false
}

func matchNATNextHop(cond map[string]any, att model.Attachment) bool {
	for key, value := range cond {
		switch key {
		case "attachmentRef", "nextHopAttachmentRef":
			if value != att.LogicalKey {
				return false
			}
		case "networkFunctionRef", "nextHopFunctionRef":
			if value != att.NetworkFunctionRef {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (e *engine) rewriteEndpoint(space string, ip netip.Addr, port int, fromCIDR, toSpace, toCIDR, poolKey string, fromPorts, toPorts *model.PortRange, preserve bool) (string, netip.Addr, int, bool) {
	if poolKey != "" {
		pool, ok := e.pools[poolKey]
		if !ok {
			return "", netip.Addr{}, 0, false
		}
		if toSpace == "" {
			toSpace = pool.AddressSpaceRef
		}
		found := false
		for _, member := range pool.Members {
			prefix, _ := netip.ParsePrefix(member.MemberCIDR)
			start, _ := netip.ParseAddr(member.StartIP)
			end, _ := netip.ParseAddr(member.EndIP)
			if prefix.IsValid() {
				start = prefix.Masked().Addr()
			}
			if start.BitLen() == ip.BitLen() && nat.PoolContains(start, prefix, start, end) {
				ip, found = start, true
				break
			}
		}
		if !found {
			return "", netip.Addr{}, 0, false
		}
	} else if toCIDR != "" {
		to, _ := netip.ParsePrefix(toCIDR)
		from, _ := netip.ParsePrefix(fromCIDR)
		if !from.IsValid() && !preserve {
			from = netip.PrefixFrom(ip, ip.BitLen())
		}
		var ok bool
		ip, ok = nat.TranslatePrefix(ip, from, to, preserve)
		if !ok {
			return "", netip.Addr{}, 0, false
		}
	}
	if toSpace != "" {
		space = toSpace
	}
	if toPorts != nil {
		if toPorts.From < 1 || toPorts.To > 65535 || toPorts.To < toPorts.From {
			return "", netip.Addr{}, 0, false
		}
		offset := 0
		if fromPorts != nil && port >= fromPorts.From {
			offset = (port - fromPorts.From) % (toPorts.To - toPorts.From + 1)
		}
		port = toPorts.From + offset
	}
	return space, ip, port, true
}

func (e *engine) resolveAlias(p packet, start string) packet {
	table := e.tableFor(position{network: start})
	if direct, ok := chooseRoute(table, p.dstIP); ok && (direct.NextHopSpaceRef == p.dstSpace ||
		e.attachments[e.nextAttachment(position{network: start}, direct)].NetworkRef == e.networkFor(p.dstSpace, p.dstIP)) {
		return p
	}
	type alias struct {
		space, rule string
		ip          netip.Addr
	}
	var candidates []alias
	for _, att := range e.doc.Spec.Attachments {
		if att.NetworkRef != start || att.Status != "active" {
			continue
		}
		for _, rule := range e.natPolicies[att.OutboundNatPolicyRef].Rules {
			if rule.Mode != "twice_nat" && rule.Mode != "static_prefix" && rule.Mode != "static_host" {
				continue
			}
			if rule.TranslateDstSpaceRef != p.dstSpace || rule.MatchDstSpaceRef == "" {
				continue
			}
			ip, ok := inverseAddress(p.dstIP, rule.TranslateDstCIDR, rule.MatchDstCIDR, rule.PreserveHostBits)
			if !ok {
				continue
			}
			test := p
			test.dstSpace, test.dstIP = rule.MatchDstSpaceRef, ip
			selected, found := chooseRoute(table, ip)
			if found && e.nextAttachment(position{network: start}, selected) == att.LogicalKey && natMatches(rule, test) {
				candidates = append(candidates, alias{test.dstSpace, rule.LogicalKey, ip})
			}
		}
	}
	for _, adv := range e.doc.Spec.RouteAdvertisements {
		if adv.Status != "active" || adv.OriginSpaceRef != p.dstSpace || adv.NatRuleRef == "" {
			continue
		}
		ip, ok := inverseAddress(p.dstIP, adv.OriginPrefix, adv.AdvertisedPrefix, true)
		if !ok {
			continue
		}
		if route, found := chooseRoute(table, ip); found && route.NextHopKind != "blackhole" && route.NextHopKind != "local" {
			candidates = append(candidates, alias{adv.AdvertisedSpaceRef, adv.NatRuleRef, ip})
		}
	}
	if len(candidates) == 0 {
		return p
	}
	chosen := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.space != chosen.space || candidate.ip != chosen.ip {
			return p
		}
	}
	e.result.ResolvedInitialDst = &InitialDestination{
		OriginalSpaceID: e.doc.ResourceID("addressSpaces", p.dstSpace), OriginalIP: p.dstIP.String(),
		TranslatedSpaceID: e.doc.ResourceID("addressSpaces", chosen.space), TranslatedIP: chosen.ip.String(),
		NATRuleKey: chosen.rule, Summary: "送信元から到達できる NAT エイリアスを初期宛先に使用しました。",
	}
	p.dstSpace, p.dstIP = chosen.space, chosen.ip
	return p
}

func inverseAddress(ip netip.Addr, fromCIDR, toCIDR string, preserve bool) (netip.Addr, bool) {
	from, _ := netip.ParsePrefix(fromCIDR)
	to, _ := netip.ParsePrefix(toCIDR)
	if !preserve && from.Bits() == ip.BitLen() && to.Bits() == ip.BitLen() {
		preserve = true
	}
	if !preserve {
		return netip.Addr{}, false
	}
	return nat.TranslatePrefix(ip, from, to, true)
}

func (e *engine) evaluateReverseNAT(policy string, p packet) (packet, string) {
	for _, rule := range e.natPolicies[policy].Rules {
		if !rule.Reversible || rule.TranslateSrcPoolRef != "" || rule.TranslateDstPoolRef != "" {
			continue
		}
		original := p.reverse()
		var ok bool
		original.srcSpace, original.srcIP, original.srcPort, ok = undoRewrite(original.srcSpace, original.srcIP, original.srcPort,
			rule.TranslateSrcSpaceRef, rule.MatchSrcSpaceRef, rule.TranslateSrcCIDR, rule.MatchSrcCIDR,
			rule.TranslateSrcPorts, rule.MatchSrcPorts, rule.PreserveHostBits)
		if !ok {
			continue
		}
		original.dstSpace, original.dstIP, original.dstPort, ok = undoRewrite(original.dstSpace, original.dstIP, original.dstPort,
			rule.TranslateDstSpaceRef, rule.MatchDstSpaceRef, rule.TranslateDstCIDR, rule.MatchDstCIDR,
			rule.TranslateDstPorts, rule.MatchDstPorts, rule.PreserveHostBits)
		if ok && natMatches(rule, original) && original.reverse() != p {
			return original.reverse(), rule.LogicalKey
		}
	}
	return p, ""
}

func undoRewrite(space string, ip netip.Addr, port int, toSpace, fromSpace, toCIDR, fromCIDR string, toPorts, fromPorts *model.PortRange, preserve bool) (string, netip.Addr, int, bool) {
	if toSpace != "" && space != toSpace {
		return "", netip.Addr{}, 0, false
	}
	if toCIDR != "" {
		var ok bool
		ip, ok = inverseAddress(ip, toCIDR, fromCIDR, preserve)
		if !ok {
			return "", netip.Addr{}, 0, false
		}
	}
	if toSpace != "" {
		if fromSpace == "" {
			return "", netip.Addr{}, 0, false
		}
		space = fromSpace
	}
	if toPorts != nil {
		if fromPorts == nil || toPorts.To-toPorts.From != fromPorts.To-fromPorts.From || !portMatches(port, toPorts) {
			return "", netip.Addr{}, 0, false
		}
		port = fromPorts.From + port - toPorts.From
	}
	return space, ip, port, true
}
