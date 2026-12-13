package model

type Snapshot struct {
	APIVersion  string                       `json:"apiVersion" yaml:"apiVersion"`
	Kind        string                       `json:"kind" yaml:"kind"`
	Metadata    Metadata                     `json:"metadata" yaml:"metadata"`
	Spec        Spec                         `json:"spec" yaml:"spec"`
	ResourceIDs map[string]map[string]string `json:"-" yaml:"-"`
}

type Metadata struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

type Spec struct {
	AddressSpaces       []AddressSpace       `json:"addressSpaces,omitempty" yaml:"addressSpaces,omitempty"`
	CloudAccounts       []CloudAccount       `json:"cloudAccounts,omitempty" yaml:"cloudAccounts,omitempty"`
	RoutingDomains      []RoutingDomain      `json:"routingDomains,omitempty" yaml:"routingDomains,omitempty"`
	Prefixes            []Prefix             `json:"prefixes,omitempty" yaml:"prefixes,omitempty"`
	IPAddresses         []IPAddress          `json:"ipAddresses,omitempty" yaml:"ipAddresses,omitempty"`
	Networks            []Network            `json:"networks,omitempty" yaml:"networks,omitempty"`
	NetworkFunctions    []NetworkFunction    `json:"networkFunctions,omitempty" yaml:"networkFunctions,omitempty"`
	RouteTables         []RouteTable         `json:"routeTables,omitempty" yaml:"routeTables,omitempty"`
	NatPools            []NatPool            `json:"natPools,omitempty" yaml:"natPools,omitempty"`
	NatPolicies         []NatPolicy          `json:"natPolicies,omitempty" yaml:"natPolicies,omitempty"`
	SecurityPolicies    []SecurityPolicy     `json:"securityPolicies,omitempty" yaml:"securityPolicies,omitempty"`
	Attachments         []Attachment         `json:"attachments,omitempty" yaml:"attachments,omitempty"`
	Connections         []Connection         `json:"connections,omitempty" yaml:"connections,omitempty"`
	RouteAdvertisements []RouteAdvertisement `json:"routeAdvertisements,omitempty" yaml:"routeAdvertisements,omitempty"`
}

type PortRange struct {
	From int `json:"from" yaml:"from"`
	To   int `json:"to" yaml:"to"`
}

type AddressSpace struct {
	LogicalKey  string         `json:"logicalKey" yaml:"logicalKey"`
	Name        string         `json:"name" yaml:"name"`
	Description string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties  map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type CloudAccount struct {
	LogicalKey        string         `json:"logicalKey" yaml:"logicalKey"`
	Provider          string         `json:"provider" yaml:"provider"`
	ExternalAccountID string         `json:"externalAccountId,omitempty" yaml:"externalAccountId,omitempty"`
	Name              string         `json:"name" yaml:"name"`
	RegionDefault     string         `json:"regionDefault,omitempty" yaml:"regionDefault,omitempty"`
	Description       string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties        map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type RoutingDomain struct {
	LogicalKey      string         `json:"logicalKey" yaml:"logicalKey"`
	CloudAccountRef string         `json:"cloudAccountRef,omitempty" yaml:"cloudAccountRef,omitempty"`
	Name            string         `json:"name" yaml:"name"`
	Kind            string         `json:"kind" yaml:"kind"`
	Description     string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties      map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type Prefix struct {
	LogicalKey      string         `json:"logicalKey" yaml:"logicalKey"`
	AddressSpaceRef string         `json:"addressSpaceRef" yaml:"addressSpaceRef"`
	ParentRef       string         `json:"parentRef,omitempty" yaml:"parentRef,omitempty"`
	CIDR            string         `json:"cidr" yaml:"cidr"`
	Role            string         `json:"role" yaml:"role"`
	Status          string         `json:"status" yaml:"status"`
	Description     string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties      map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type IPAddress struct {
	LogicalKey      string         `json:"logicalKey" yaml:"logicalKey"`
	AddressSpaceRef string         `json:"addressSpaceRef" yaml:"addressSpaceRef"`
	PrefixRef       string         `json:"prefixRef,omitempty" yaml:"prefixRef,omitempty"`
	Address         string         `json:"address" yaml:"address"`
	Role            string         `json:"role,omitempty" yaml:"role,omitempty"`
	Status          string         `json:"status" yaml:"status"`
	DNSName         string         `json:"dnsName,omitempty" yaml:"dnsName,omitempty"`
	Description     string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties      map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type Network struct {
	LogicalKey              string         `json:"logicalKey" yaml:"logicalKey"`
	AddressSpaceRef         string         `json:"addressSpaceRef" yaml:"addressSpaceRef"`
	CloudAccountRef         string         `json:"cloudAccountRef,omitempty" yaml:"cloudAccountRef,omitempty"`
	ParentNetworkRef        string         `json:"parentNetworkRef,omitempty" yaml:"parentNetworkRef,omitempty"`
	DefaultRoutingDomainRef string         `json:"defaultRoutingDomainRef,omitempty" yaml:"defaultRoutingDomainRef,omitempty"`
	Name                    string         `json:"name" yaml:"name"`
	Kind                    string         `json:"kind" yaml:"kind"`
	Region                  string         `json:"region,omitempty" yaml:"region,omitempty"`
	AvailabilityZone        string         `json:"availabilityZone,omitempty" yaml:"availabilityZone,omitempty"`
	ExternalID              string         `json:"externalId,omitempty" yaml:"externalId,omitempty"`
	Description             string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties              map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
	PrefixRefs              []string       `json:"prefixRefs,omitempty" yaml:"prefixRefs,omitempty"`
}

type NetworkFunction struct {
	LogicalKey       string         `json:"logicalKey" yaml:"logicalKey"`
	CloudAccountRef  string         `json:"cloudAccountRef,omitempty" yaml:"cloudAccountRef,omitempty"`
	RoutingDomainRef string         `json:"routingDomainRef,omitempty" yaml:"routingDomainRef,omitempty"`
	Name             string         `json:"name" yaml:"name"`
	Kind             string         `json:"kind" yaml:"kind"`
	Provider         string         `json:"provider" yaml:"provider"`
	Region           string         `json:"region,omitempty" yaml:"region,omitempty"`
	ExternalID       string         `json:"externalId,omitempty" yaml:"externalId,omitempty"`
	Description      string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties       map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type RouteTable struct {
	LogicalKey       string         `json:"logicalKey" yaml:"logicalKey"`
	RoutingDomainRef string         `json:"routingDomainRef" yaml:"routingDomainRef"`
	Name             string         `json:"name" yaml:"name"`
	Kind             string         `json:"kind" yaml:"kind"`
	ExternalID       string         `json:"externalId,omitempty" yaml:"externalId,omitempty"`
	Description      string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties       map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
	Entries          []RouteEntry   `json:"entries,omitempty" yaml:"entries,omitempty"`
}

type NatPool struct {
	LogicalKey      string          `json:"logicalKey" yaml:"logicalKey"`
	AddressSpaceRef string          `json:"addressSpaceRef" yaml:"addressSpaceRef"`
	Name            string          `json:"name" yaml:"name"`
	Description     string          `json:"description,omitempty" yaml:"description,omitempty"`
	Properties      map[string]any  `json:"properties,omitempty" yaml:"properties,omitempty"`
	Members         []NatPoolMember `json:"members,omitempty" yaml:"members,omitempty"`
}

type NatPolicy struct {
	LogicalKey  string         `json:"logicalKey" yaml:"logicalKey"`
	Name        string         `json:"name" yaml:"name"`
	Description string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties  map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
	Rules       []NatRule      `json:"rules,omitempty" yaml:"rules,omitempty"`
}

type SecurityPolicy struct {
	LogicalKey            string         `json:"logicalKey" yaml:"logicalKey"`
	CloudAccountRef       string         `json:"cloudAccountRef,omitempty" yaml:"cloudAccountRef,omitempty"`
	Name                  string         `json:"name" yaml:"name"`
	Kind                  string         `json:"kind" yaml:"kind"`
	Completeness          string         `json:"completeness" yaml:"completeness"`
	DefaultInboundAction  string         `json:"defaultInboundAction" yaml:"defaultInboundAction"`
	DefaultOutboundAction string         `json:"defaultOutboundAction" yaml:"defaultOutboundAction"`
	ExternalID            string         `json:"externalId,omitempty" yaml:"externalId,omitempty"`
	Description           string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties            map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
	Rules                 []SecurityRule `json:"rules,omitempty" yaml:"rules,omitempty"`
}

type Attachment struct {
	LogicalKey              string         `json:"logicalKey" yaml:"logicalKey"`
	Name                    string         `json:"name" yaml:"name"`
	Kind                    string         `json:"kind" yaml:"kind"`
	NetworkRef              string         `json:"networkRef,omitempty" yaml:"networkRef,omitempty"`
	NetworkFunctionRef      string         `json:"networkFunctionRef,omitempty" yaml:"networkFunctionRef,omitempty"`
	RoutingDomainRef        string         `json:"routingDomainRef,omitempty" yaml:"routingDomainRef,omitempty"`
	AssociatedRouteTableRef string         `json:"associatedRouteTableRef,omitempty" yaml:"associatedRouteTableRef,omitempty"`
	ImportPolicy            map[string]any `json:"importPolicy,omitempty" yaml:"importPolicy,omitempty"`
	ExportPolicy            map[string]any `json:"exportPolicy,omitempty" yaml:"exportPolicy,omitempty"`
	InboundNatPolicyRef     string         `json:"inboundNatPolicyRef,omitempty" yaml:"inboundNatPolicyRef,omitempty"`
	OutboundNatPolicyRef    string         `json:"outboundNatPolicyRef,omitempty" yaml:"outboundNatPolicyRef,omitempty"`
	SecurityPolicyRef       string         `json:"securityPolicyRef,omitempty" yaml:"securityPolicyRef,omitempty"`
	Status                  string         `json:"status" yaml:"status"`
	ExternalID              string         `json:"externalId,omitempty" yaml:"externalId,omitempty"`
	Description             string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties              map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
	PropagateTo             []string       `json:"propagateTo,omitempty" yaml:"propagateTo,omitempty"`
}

type Connection struct {
	LogicalKey          string         `json:"logicalKey" yaml:"logicalKey"`
	Name                string         `json:"name" yaml:"name"`
	Kind                string         `json:"kind" yaml:"kind"`
	SourceAttachmentRef string         `json:"sourceAttachmentRef" yaml:"sourceAttachmentRef"`
	TargetAttachmentRef string         `json:"targetAttachmentRef" yaml:"targetAttachmentRef"`
	BGPEnabled          bool           `json:"bgpEnabled,omitempty" yaml:"bgpEnabled,omitempty"`
	BandwidthMbps       int            `json:"bandwidthMbps,omitempty" yaml:"bandwidthMbps,omitempty"`
	Status              string         `json:"status" yaml:"status"`
	ExternalID          string         `json:"externalId,omitempty" yaml:"externalId,omitempty"`
	Description         string         `json:"description,omitempty" yaml:"description,omitempty"`
	Properties          map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type RouteAdvertisement struct {
	LogicalKey         string         `json:"logicalKey" yaml:"logicalKey"`
	OriginSpaceRef     string         `json:"originSpaceRef" yaml:"originSpaceRef"`
	OriginPrefix       string         `json:"originPrefix" yaml:"originPrefix"`
	AdvertisedSpaceRef string         `json:"advertisedSpaceRef" yaml:"advertisedSpaceRef"`
	AdvertisedPrefix   string         `json:"advertisedPrefix" yaml:"advertisedPrefix"`
	ViaAttachmentRef   string         `json:"viaAttachmentRef,omitempty" yaml:"viaAttachmentRef,omitempty"`
	ViaConnectionRef   string         `json:"viaConnectionRef,omitempty" yaml:"viaConnectionRef,omitempty"`
	Protocol           string         `json:"protocol" yaml:"protocol"`
	NatRuleRef         string         `json:"natRuleRef,omitempty" yaml:"natRuleRef,omitempty"`
	Status             string         `json:"status" yaml:"status"`
	Properties         map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type RouteEntry struct {
	LogicalKey           string         `json:"logicalKey" yaml:"logicalKey"`
	Destination          string         `json:"destination" yaml:"destination"`
	NextHopKind          string         `json:"nextHopKind" yaml:"nextHopKind"`
	NextHopAttachmentRef string         `json:"nextHopAttachmentRef,omitempty" yaml:"nextHopAttachmentRef,omitempty"`
	NextHopFunctionRef   string         `json:"nextHopFunctionRef,omitempty" yaml:"nextHopFunctionRef,omitempty"`
	NextHopConnectionRef string         `json:"nextHopConnectionRef,omitempty" yaml:"nextHopConnectionRef,omitempty"`
	NextHopSpaceRef      string         `json:"nextHopSpaceRef,omitempty" yaml:"nextHopSpaceRef,omitempty"`
	NextHopIP            string         `json:"nextHopIp,omitempty" yaml:"nextHopIp,omitempty"`
	MatchCondition       map[string]any `json:"matchCondition,omitempty" yaml:"matchCondition,omitempty"`
	Origin               string         `json:"origin" yaml:"origin"`
	Priority             int            `json:"priority,omitempty" yaml:"priority,omitempty"`
	AdminDistance        int            `json:"adminDistance,omitempty" yaml:"adminDistance,omitempty"`
	Metric               int            `json:"metric,omitempty" yaml:"metric,omitempty"`
	Active               *bool          `json:"active,omitempty" yaml:"active,omitempty"`
	Description          string         `json:"description,omitempty" yaml:"description,omitempty"`
}

type NatPoolMember struct {
	LogicalKey string `json:"logicalKey" yaml:"logicalKey"`
	MemberCIDR string `json:"memberCidr,omitempty" yaml:"memberCidr,omitempty"`
	StartIP    string `json:"startIp,omitempty" yaml:"startIp,omitempty"`
	EndIP      string `json:"endIp,omitempty" yaml:"endIp,omitempty"`
}

type NatRule struct {
	LogicalKey           string         `json:"logicalKey" yaml:"logicalKey"`
	Priority             int            `json:"priority" yaml:"priority"`
	Mode                 string         `json:"mode" yaml:"mode"`
	Description          string         `json:"description,omitempty" yaml:"description,omitempty"`
	MatchSrcSpaceRef     string         `json:"matchSrcSpaceRef,omitempty" yaml:"matchSrcSpaceRef,omitempty"`
	MatchSrcCIDR         string         `json:"matchSrcCidr,omitempty" yaml:"matchSrcCidr,omitempty"`
	MatchDstSpaceRef     string         `json:"matchDstSpaceRef,omitempty" yaml:"matchDstSpaceRef,omitempty"`
	MatchDstCIDR         string         `json:"matchDstCidr,omitempty" yaml:"matchDstCidr,omitempty"`
	MatchProtocol        string         `json:"matchProtocol,omitempty" yaml:"matchProtocol,omitempty"`
	MatchSrcPorts        *PortRange     `json:"matchSrcPorts,omitempty" yaml:"matchSrcPorts,omitempty"`
	MatchDstPorts        *PortRange     `json:"matchDstPorts,omitempty" yaml:"matchDstPorts,omitempty"`
	MatchNextHop         map[string]any `json:"matchNextHop,omitempty" yaml:"matchNextHop,omitempty"`
	TranslateSrcSpaceRef string         `json:"translateSrcSpaceRef,omitempty" yaml:"translateSrcSpaceRef,omitempty"`
	TranslateSrcCIDR     string         `json:"translateSrcCidr,omitempty" yaml:"translateSrcCidr,omitempty"`
	TranslateSrcPoolRef  string         `json:"translateSrcPoolRef,omitempty" yaml:"translateSrcPoolRef,omitempty"`
	TranslateSrcPorts    *PortRange     `json:"translateSrcPorts,omitempty" yaml:"translateSrcPorts,omitempty"`
	TranslateDstSpaceRef string         `json:"translateDstSpaceRef,omitempty" yaml:"translateDstSpaceRef,omitempty"`
	TranslateDstCIDR     string         `json:"translateDstCidr,omitempty" yaml:"translateDstCidr,omitempty"`
	TranslateDstPoolRef  string         `json:"translateDstPoolRef,omitempty" yaml:"translateDstPoolRef,omitempty"`
	TranslateDstPorts    *PortRange     `json:"translateDstPorts,omitempty" yaml:"translateDstPorts,omitempty"`
	PreserveHostBits     bool           `json:"preserveHostBits,omitempty" yaml:"preserveHostBits,omitempty"`
	Stateful             bool           `json:"stateful,omitempty" yaml:"stateful,omitempty"`
	Reversible           bool           `json:"reversible,omitempty" yaml:"reversible,omitempty"`
	Enabled              *bool          `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Properties           map[string]any `json:"properties,omitempty" yaml:"properties,omitempty"`
}

type SecurityRule struct {
	LogicalKey  string     `json:"logicalKey" yaml:"logicalKey"`
	Direction   string     `json:"direction" yaml:"direction"`
	Priority    int        `json:"priority" yaml:"priority"`
	Action      string     `json:"action" yaml:"action"`
	Protocol    string     `json:"protocol" yaml:"protocol"`
	SrcSpaceRef string     `json:"srcSpaceRef,omitempty" yaml:"srcSpaceRef,omitempty"`
	SrcCIDR     string     `json:"srcCidr,omitempty" yaml:"srcCidr,omitempty"`
	SrcPorts    *PortRange `json:"srcPorts,omitempty" yaml:"srcPorts,omitempty"`
	DstSpaceRef string     `json:"dstSpaceRef,omitempty" yaml:"dstSpaceRef,omitempty"`
	DstCIDR     string     `json:"dstCidr,omitempty" yaml:"dstCidr,omitempty"`
	DstPorts    *PortRange `json:"dstPorts,omitempty" yaml:"dstPorts,omitempty"`
	Stateful    bool       `json:"stateful,omitempty" yaml:"stateful,omitempty"`
	Description string     `json:"description,omitempty" yaml:"description,omitempty"`
}
