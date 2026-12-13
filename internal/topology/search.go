package topology

import (
	"net/netip"
	"slices"

	"github.com/h-tsuboi918/astrolis/internal/model"
	"github.com/h-tsuboi918/astrolis/internal/nat"
)

type Space struct {
	AddressSpaceID   string `json:"addressSpaceId"`
	AddressSpaceKey  string `json:"addressSpaceKey"`
	AddressSpaceName string `json:"addressSpaceName"`
}

type Prefix struct {
	Space
	PrefixID  string `json:"prefixId"`
	PrefixKey string `json:"prefixKey"`
	CIDR      string `json:"cidr"`
}

type Overlap struct {
	Left  Prefix `json:"left"`
	Right Prefix `json:"right"`
}

type PrefixMatch struct {
	Prefix
	Role           string   `json:"role"`
	MatchedNodeIDs []string `json:"matchedNodeIds"`
}

type Alias struct {
	Direction          string   `json:"direction"`
	OriginalSpaceID    string   `json:"originalSpaceId,omitempty"`
	OriginalSpaceKey   string   `json:"originalSpaceKey,omitempty"`
	OriginalIP         string   `json:"originalIp,omitempty"`
	TranslatedSpaceID  string   `json:"translatedSpaceId,omitempty"`
	TranslatedSpaceKey string   `json:"translatedSpaceKey,omitempty"`
	TranslatedIP       string   `json:"translatedIp,omitempty"`
	TranslatedRange    string   `json:"translatedRange,omitempty"`
	NatPolicyKey       string   `json:"natPolicyKey"`
	NatRuleID          string   `json:"natRuleId"`
	NatRuleKey         string   `json:"natRuleKey"`
	NatMode            string   `json:"natMode"`
	PreserveHostBits   bool     `json:"preserveHostBits"`
	AttachmentKey      string   `json:"attachmentKey,omitempty"`
	AdvertisedCIDR     string   `json:"advertisedCidr,omitempty"`
	HighlightNodeIDs   []string `json:"highlightNodeIds"`
}

type LookupResult struct {
	QueryIP  string        `json:"queryIp"`
	Prefixes []PrefixMatch `json:"prefixes"`
	Aliases  []Alias       `json:"aliases"`
}

func spaces(doc *model.Snapshot) map[string]Space {
	m := make(map[string]Space, len(doc.Spec.AddressSpaces))
	for _, space := range doc.Spec.AddressSpaces {
		m[space.LogicalKey] = Space{doc.ResourceID("addressSpaces", space.LogicalKey), space.LogicalKey, space.Name}
	}
	return m
}

func prefixRef(doc *model.Snapshot, space Space, p model.Prefix) Prefix {
	return Prefix{space, doc.ResourceID("prefixes", p.LogicalKey), p.LogicalKey, p.CIDR}
}

func Overlaps(doc *model.Snapshot) []Overlap {
	refs := spaces(doc)
	prefixes := doc.Spec.Prefixes
	out := []Overlap{}
	parsed := make([]netip.Prefix, len(prefixes))
	for i, p := range prefixes {
		parsed[i], _ = netip.ParsePrefix(p.CIDR)
	}
	for i, left := range prefixes {
		for j := i + 1; j < len(prefixes); j++ {
			right := prefixes[j]
			if left.AddressSpaceRef != right.AddressSpaceRef && parsed[i].Overlaps(parsed[j]) {
				out = append(out, Overlap{prefixRef(doc, refs[left.AddressSpaceRef], left), prefixRef(doc, refs[right.AddressSpaceRef], right)})
			}
		}
	}
	return out
}

func matchNodes(doc *model.Snapshot, space string, ip netip.Addr) []string {
	out := []string{}
	parentKeys := map[string]bool{}
	for _, p := range doc.Spec.Prefixes {
		cidr, _ := netip.ParsePrefix(p.CIDR)
		if p.AddressSpaceRef == space && cidr.Contains(ip) {
			out = append(out, "prefix:"+p.LogicalKey)
			parentKeys[p.LogicalKey] = true
		}
	}
	for _, n := range doc.Spec.Networks {
		if n.AddressSpaceRef == space && slices.ContainsFunc(n.PrefixRefs, func(key string) bool { return parentKeys[key] }) {
			out = append(out, "net:"+n.LogicalKey)
			for _, a := range doc.Spec.Attachments {
				id := logicalAttachmentNode(a)
				if a.NetworkRef == n.LogicalKey && a.NetworkFunctionRef != "" && !slices.Contains(out, id) {
					out = append(out, id)
				}
			}
		}
	}
	return out
}

type mapping struct{ fromSpace, fromCIDR, toSpace, toCIDR, pool string }

func mappings(rule model.NatRule) [2]mapping {
	return [2]mapping{
		{rule.MatchSrcSpaceRef, rule.MatchSrcCIDR, rule.TranslateSrcSpaceRef, rule.TranslateSrcCIDR, rule.TranslateSrcPoolRef},
		{rule.MatchDstSpaceRef, rule.MatchDstCIDR, rule.TranslateDstSpaceRef, rule.TranslateDstCIDR, rule.TranslateDstPoolRef},
	}
}

func Lookup(doc *model.Snapshot, ip netip.Addr) LookupResult {
	out := LookupResult{ip.String(), []PrefixMatch{}, []Alias{}}
	refs := spaces(doc)
	for _, p := range doc.Spec.Prefixes {
		cidr, _ := netip.ParsePrefix(p.CIDR)
		if cidr.Contains(ip) {
			out.Prefixes = append(out.Prefixes, PrefixMatch{prefixRef(doc, refs[p.AddressSpaceRef], p), p.Role, matchNodes(doc, p.AddressSpaceRef, ip)})
		}
	}
	for _, policy := range doc.Spec.NatPolicies {
		for _, rule := range policy.Rules {
			if rule.Mode == "identity" || rule.Enabled != nil && !*rule.Enabled {
				continue
			}
			base := Alias{NatPolicyKey: policy.LogicalKey, NatRuleKey: rule.LogicalKey, NatRuleID: doc.ResourceID("natRules", policy.LogicalKey+"/"+rule.LogicalKey), NatMode: rule.Mode, PreserveHostBits: rule.PreserveHostBits, HighlightNodeIDs: []string{}}
			for _, a := range doc.Spec.Attachments {
				if a.InboundNatPolicyRef == policy.LogicalKey || a.OutboundNatPolicyRef == policy.LogicalKey {
					if base.AttachmentKey == "" {
						base.AttachmentKey = a.LogicalKey
					}
					base.HighlightNodeIDs = append(base.HighlightNodeIDs, "att:"+a.LogicalKey)
					if id := logicalAttachmentNode(a); a.NetworkFunctionRef != "" && !slices.Contains(base.HighlightNodeIDs, id) {
						base.HighlightNodeIDs = append(base.HighlightNodeIDs, id)
					}
				}
			}
			for _, adv := range doc.Spec.RouteAdvertisements {
				if adv.NatRuleRef == rule.LogicalKey {
					base.AdvertisedCIDR = adv.AdvertisedPrefix
					break
				}
			}
			for _, mapping := range mappings(rule) {
				a := base
				a.OriginalSpaceKey, a.TranslatedSpaceKey = mapping.fromSpace, mapping.toSpace
				a.OriginalSpaceID, a.TranslatedSpaceID = refs[mapping.fromSpace].AddressSpaceID, refs[mapping.toSpace].AddressSpaceID
				from, _ := netip.ParsePrefix(mapping.fromCIDR)
				to, _ := netip.ParsePrefix(mapping.toCIDR)
				if mapping.pool != "" {
					for _, pool := range doc.Spec.NatPools {
						if pool.LogicalKey != mapping.pool {
							continue
						}
						a.TranslatedSpaceKey = pool.AddressSpaceRef
						a.TranslatedSpaceID = refs[pool.AddressSpaceRef].AddressSpaceID
						for _, member := range pool.Members {
							cidr, _ := netip.ParsePrefix(member.MemberCIDR)
							start, _ := netip.ParseAddr(member.StartIP)
							end, _ := netip.ParseAddr(member.EndIP)
							candidate := a
							candidate.Direction = "pool_candidate"
							candidate.TranslatedRange = member.MemberCIDR
							if candidate.TranslatedRange == "" {
								candidate.TranslatedRange = member.StartIP + "–" + member.EndIP
							}
							switch {
							case nat.PoolContains(ip, cidr, start, end):
								candidate.TranslatedIP = ip.String()
								candidate.HighlightNodeIDs = aliasNodes(doc, candidate, netip.Addr{}, ip)
							case from.Contains(ip):
								candidate.OriginalIP = ip.String()
								candidate.HighlightNodeIDs = aliasNodes(doc, candidate, ip, netip.Addr{})
							default:
								continue
							}
							out.Aliases = append(out.Aliases, candidate)
						}
					}
					continue
				}
				if translated, ok := nat.TranslatePrefix(ip, from, to, rule.PreserveHostBits); ok {
					forward := a
					forward.Direction, forward.OriginalIP, forward.TranslatedIP = "forward", ip.String(), translated.String()
					forward.HighlightNodeIDs = aliasNodes(doc, forward, ip, translated)
					out.Aliases = append(out.Aliases, forward)
				}
				if !rule.PreserveHostBits && from.IsValid() && from.Bits() != from.Addr().BitLen() {
					continue
				}
				if rule.Mode == "masquerade" || rule.Mode == "dynamic_pool" {
					continue
				}
				if original, ok := nat.TranslatePrefix(ip, to, from, rule.PreserveHostBits); ok {
					a.Direction, a.OriginalIP, a.TranslatedIP = "reverse", original.String(), ip.String()
					a.HighlightNodeIDs = aliasNodes(doc, a, original, ip)
					out.Aliases = append(out.Aliases, a)
				}
			}
		}
	}
	return out
}

func aliasNodes(doc *model.Snapshot, a Alias, original, translated netip.Addr) []string {
	out := slices.Clone(a.HighlightNodeIDs)
	for _, id := range append(matchNodes(doc, a.OriginalSpaceKey, original), matchNodes(doc, a.TranslatedSpaceKey, translated)...) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
