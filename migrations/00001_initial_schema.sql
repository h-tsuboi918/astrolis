-- +goose Up

CREATE EXTENSION IF NOT EXISTS btree_gist;

-- テナント・認証
CREATE TABLE workspaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE principals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subject TEXT NOT NULL,
    issuer TEXT NOT NULL,
    email TEXT,
    display_name TEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (issuer, subject)
);

CREATE TABLE workspace_members (
    workspace_id UUID NOT NULL REFERENCES workspaces (id),
    principal_id UUID NOT NULL REFERENCES principals (id),
    role TEXT NOT NULL CHECK (role IN ('viewer', 'editor', 'collector', 'admin')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, principal_id)
);

CREATE TABLE api_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces (id),
    created_by_principal_id UUID REFERENCES principals (id),
    name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('collector', 'editor', 'viewer')),
    token_prefix TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces (id),
    base_snapshot_id UUID,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('working', 'design', 'discovered', 'plan')),
    is_immutable BOOLEAN NOT NULL DEFAULT FALSE,
    source_label TEXT,
    description TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by_principal_id UUID REFERENCES principals (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, workspace_id),
    FOREIGN KEY (base_snapshot_id, workspace_id) REFERENCES snapshots (id, workspace_id)
);

CREATE TABLE collection_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces (id),
    snapshot_id UUID,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('aws', 'azure', 'gcp', 'onprem', 'nautobot', 'netbox', 'yaml_import')),
    status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'cancelled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    result JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_code TEXT,
    error_message TEXT,
    FOREIGN KEY (snapshot_id, workspace_id) REFERENCES snapshots (id, workspace_id)
);

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces (id),
    principal_id UUID REFERENCES principals (id),
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id UUID,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- IPAM
CREATE TABLE address_spaces (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id)
);

CREATE TABLE prefixes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    address_space_id UUID NOT NULL,
    parent_id UUID,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    cidr CIDR NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('container', 'vpc_block', 'subnet', 'nat_pool', 'loopback', 'point_to_point', 'other')),
    status TEXT NOT NULL CHECK (status IN ('active', 'reserved', 'planned', 'deprecated')),
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (snapshot_id, address_space_id, cidr),
    UNIQUE (id, snapshot_id),
    UNIQUE (id, snapshot_id, address_space_id),
    FOREIGN KEY (address_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (parent_id, snapshot_id, address_space_id) REFERENCES prefixes (id, snapshot_id, address_space_id)
);

CREATE TABLE ip_addresses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    address_space_id UUID NOT NULL,
    prefix_id UUID,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    address INET NOT NULL,
    role TEXT,
    status TEXT NOT NULL CHECK (status IN ('active', 'reserved', 'dhcp', 'deprecated')),
    dns_name TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, address_space_id, address),
    CHECK (host(address)::inet = address),
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (address_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (prefix_id, snapshot_id, address_space_id) REFERENCES prefixes (id, snapshot_id, address_space_id)
);

-- トポロジー
CREATE TABLE cloud_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    provider TEXT NOT NULL CHECK (provider IN ('aws', 'azure', 'gcp', 'onprem', 'other')),
    external_account_id TEXT,
    name TEXT NOT NULL,
    region_default TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id)
);

CREATE TABLE routing_domains (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    cloud_account_id UUID,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('vpc', 'vrf', 'transit_hub', 'virtual_wan', 'ncc_hub', 'global', 'other')),
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (cloud_account_id, snapshot_id) REFERENCES cloud_accounts (id, snapshot_id)
);

CREATE TABLE networks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    address_space_id UUID NOT NULL,
    cloud_account_id UUID,
    parent_network_id UUID,
    default_routing_domain_id UUID,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('vpc', 'vnet', 'subnet', 'vlan', 'lan_segment', 'other')),
    region TEXT,
    availability_zone TEXT,
    external_id TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    UNIQUE (id, snapshot_id, address_space_id),
    FOREIGN KEY (address_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (cloud_account_id, snapshot_id) REFERENCES cloud_accounts (id, snapshot_id),
    FOREIGN KEY (parent_network_id, snapshot_id, address_space_id) REFERENCES networks (id, snapshot_id, address_space_id),
    FOREIGN KEY (default_routing_domain_id, snapshot_id) REFERENCES routing_domains (id, snapshot_id)
);

CREATE TABLE network_prefixes (
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    address_space_id UUID NOT NULL,
    network_id UUID NOT NULL,
    prefix_id UUID NOT NULL,
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (snapshot_id, network_id, prefix_id),
    FOREIGN KEY (address_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (network_id, snapshot_id, address_space_id) REFERENCES networks (id, snapshot_id, address_space_id),
    FOREIGN KEY (prefix_id, snapshot_id, address_space_id) REFERENCES prefixes (id, snapshot_id, address_space_id)
);

CREATE TABLE network_functions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    cloud_account_id UUID,
    routing_domain_id UUID,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('transit_hub', 'nat_gateway', 'vpn_gateway', 'firewall', 'router', 'load_balancer', 'service_endpoint', 'other')),
    provider TEXT NOT NULL CHECK (provider IN ('aws', 'azure', 'gcp', 'onprem', 'other')),
    region TEXT,
    external_id TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (cloud_account_id, snapshot_id) REFERENCES cloud_accounts (id, snapshot_id),
    FOREIGN KEY (routing_domain_id, snapshot_id) REFERENCES routing_domains (id, snapshot_id)
);

-- ルーティング
CREATE TABLE route_tables (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    routing_domain_id UUID NOT NULL,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('subnet', 'main', 'transit_gateway', 'vrf', 'effective', 'system', 'other')),
    external_id TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (routing_domain_id, snapshot_id) REFERENCES routing_domains (id, snapshot_id)
);

-- NAT・セキュリティ
CREATE TABLE nat_pools (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    address_space_id UUID NOT NULL,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    UNIQUE (id, snapshot_id, address_space_id),
    FOREIGN KEY (address_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id)
);

CREATE TABLE nat_pool_members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    nat_pool_id UUID NOT NULL,
    address_space_id UUID NOT NULL,
    member_cidr CIDR,
    start_ip INET,
    end_ip INET,
    CHECK ((member_cidr IS NOT NULL AND start_ip IS NULL AND end_ip IS NULL) OR
           (member_cidr IS NULL AND start_ip IS NOT NULL AND end_ip IS NOT NULL AND
            family(start_ip) = family(end_ip) AND host(start_ip)::inet = start_ip AND
            host(end_ip)::inet = end_ip AND start_ip <= end_ip)),
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (nat_pool_id, snapshot_id, address_space_id) REFERENCES nat_pools (id, snapshot_id, address_space_id),
    FOREIGN KEY (address_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id)
);

CREATE TABLE nat_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id)
);

CREATE TABLE security_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    cloud_account_id UUID,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('security_group', 'nsg', 'network_acl', 'cloud_firewall', 'onprem_firewall', 'other')),
    completeness TEXT NOT NULL CHECK (completeness IN ('complete', 'partial', 'incomplete')),
    default_inbound_action TEXT NOT NULL CHECK (default_inbound_action IN ('allow', 'deny', 'unknown')),
    default_outbound_action TEXT NOT NULL CHECK (default_outbound_action IN ('allow', 'deny', 'unknown')),
    external_id TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (cloud_account_id, snapshot_id) REFERENCES cloud_accounts (id, snapshot_id)
);

-- トポロジー
CREATE TABLE attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('tgw_vpc', 'tgw_vpn', 'tgw_dx', 'tgw_peering', 'vwan_connection', 'ncc_spoke', 'router_interface', 'nat_attachment', 'endpoint_interface', 'other')),
    network_id UUID,
    network_function_id UUID,
    routing_domain_id UUID,
    associated_route_table_id UUID,
    inbound_nat_policy_id UUID,
    outbound_nat_policy_id UUID,
    security_policy_id UUID,
    import_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    export_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL CHECK (status IN ('active', 'pending', 'down', 'detached')),
    external_id TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    CHECK (network_id IS NOT NULL OR network_function_id IS NOT NULL),
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (network_id, snapshot_id) REFERENCES networks (id, snapshot_id),
    FOREIGN KEY (network_function_id, snapshot_id) REFERENCES network_functions (id, snapshot_id),
    FOREIGN KEY (routing_domain_id, snapshot_id) REFERENCES routing_domains (id, snapshot_id),
    FOREIGN KEY (associated_route_table_id, snapshot_id) REFERENCES route_tables (id, snapshot_id),
    FOREIGN KEY (inbound_nat_policy_id, snapshot_id) REFERENCES nat_policies (id, snapshot_id),
    FOREIGN KEY (outbound_nat_policy_id, snapshot_id) REFERENCES nat_policies (id, snapshot_id),
    FOREIGN KEY (security_policy_id, snapshot_id) REFERENCES security_policies (id, snapshot_id)
);

CREATE TABLE connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('vpn', 'direct_connect', 'express_route', 'cloud_interconnect', 'vpc_peering', 'vnet_peering', 'transit_peering', 'physical_link', 'other')),
    source_attachment_id UUID NOT NULL,
    target_attachment_id UUID NOT NULL,
    bgp_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    bandwidth_mbps INTEGER,
    status TEXT NOT NULL CHECK (status IN ('active', 'degraded', 'down', 'planned')),
    external_id TEXT,
    description TEXT,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    CHECK (source_attachment_id <> target_attachment_id),
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (source_attachment_id, snapshot_id) REFERENCES attachments (id, snapshot_id),
    FOREIGN KEY (target_attachment_id, snapshot_id) REFERENCES attachments (id, snapshot_id)
);

-- ルーティング
CREATE TABLE route_propagations (
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    attachment_id UUID NOT NULL,
    route_table_id UUID NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    filter_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (snapshot_id, attachment_id, route_table_id),
    FOREIGN KEY (attachment_id, snapshot_id) REFERENCES attachments (id, snapshot_id),
    FOREIGN KEY (route_table_id, snapshot_id) REFERENCES route_tables (id, snapshot_id)
);

CREATE TABLE route_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    route_table_id UUID NOT NULL,
    destination CIDR NOT NULL,
    next_hop_kind TEXT NOT NULL CHECK (next_hop_kind IN ('attachment', 'network_function', 'connection', 'ip_address', 'local', 'internet', 'blackhole')),
    next_hop_attachment_id UUID,
    next_hop_function_id UUID,
    next_hop_connection_id UUID,
    next_hop_space_id UUID,
    next_hop_ip INET,
    origin TEXT NOT NULL CHECK (origin IN ('static', 'connected', 'bgp', 'propagated', 'system', 'nat_auto')),
    priority INTEGER NOT NULL DEFAULT 100,
    admin_distance INTEGER NOT NULL DEFAULT 1,
    metric INTEGER NOT NULL DEFAULT 0,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    match_condition JSONB NOT NULL DEFAULT '{}'::jsonb,
    description TEXT,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (route_table_id, snapshot_id) REFERENCES route_tables (id, snapshot_id),
    FOREIGN KEY (next_hop_attachment_id, snapshot_id) REFERENCES attachments (id, snapshot_id),
    FOREIGN KEY (next_hop_function_id, snapshot_id) REFERENCES network_functions (id, snapshot_id),
    FOREIGN KEY (next_hop_connection_id, snapshot_id) REFERENCES connections (id, snapshot_id),
    FOREIGN KEY (next_hop_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id)
);

-- NAT・セキュリティ
CREATE TABLE nat_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    nat_policy_id UUID NOT NULL,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    priority INTEGER NOT NULL,
    mode TEXT NOT NULL CHECK (mode IN ('static_host', 'static_prefix', 'dynamic_pool', 'masquerade', 'port_translation', 'twice_nat', 'identity')),
    description TEXT,
    match_src_space_id UUID,
    match_src_cidr CIDR,
    match_dst_space_id UUID,
    match_dst_cidr CIDR,
    match_protocol TEXT NOT NULL CHECK (match_protocol IN ('any', 'tcp', 'udp', 'icmp')) DEFAULT 'any',
    match_src_ports INT4RANGE CHECK (NOT isempty(match_src_ports) AND match_src_ports <@ '[1,65536)'::int4range),
    match_dst_ports INT4RANGE CHECK (NOT isempty(match_dst_ports) AND match_dst_ports <@ '[1,65536)'::int4range),
    match_next_hop JSONB NOT NULL DEFAULT '{}'::jsonb,
    translate_src_space_id UUID,
    translate_src_cidr CIDR,
    translate_src_pool_id UUID,
    translate_src_ports INT4RANGE CHECK (NOT isempty(translate_src_ports) AND translate_src_ports <@ '[1,65536)'::int4range),
    translate_dst_space_id UUID,
    translate_dst_cidr CIDR,
    translate_dst_pool_id UUID,
    translate_dst_ports INT4RANGE CHECK (NOT isempty(translate_dst_ports) AND translate_dst_ports <@ '[1,65536)'::int4range),
    preserve_host_bits BOOLEAN NOT NULL DEFAULT FALSE,
    stateful BOOLEAN NOT NULL DEFAULT TRUE,
    reversible BOOLEAN NOT NULL DEFAULT FALSE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (nat_policy_id, snapshot_id) REFERENCES nat_policies (id, snapshot_id),
    FOREIGN KEY (match_src_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (match_dst_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (translate_src_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    CHECK (translate_src_pool_id IS NULL OR translate_src_space_id IS NOT NULL),
    FOREIGN KEY (translate_src_pool_id, snapshot_id, translate_src_space_id) REFERENCES nat_pools (id, snapshot_id, address_space_id),
    FOREIGN KEY (translate_dst_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    CHECK (translate_dst_pool_id IS NULL OR translate_dst_space_id IS NOT NULL),
    FOREIGN KEY (translate_dst_pool_id, snapshot_id, translate_dst_space_id) REFERENCES nat_pools (id, snapshot_id, address_space_id)
);

-- ルーティング
CREATE TABLE route_advertisements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    origin_space_id UUID NOT NULL,
    origin_prefix CIDR NOT NULL,
    advertised_space_id UUID NOT NULL,
    advertised_prefix CIDR NOT NULL,
    via_attachment_id UUID,
    via_connection_id UUID,
    protocol TEXT NOT NULL CHECK (protocol IN ('bgp', 'static_sync', 'system')),
    nat_rule_id UUID,
    status TEXT NOT NULL CHECK (status IN ('active', 'filtered', 'withdrawn')),
    properties JSONB NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (origin_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (advertised_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (via_attachment_id, snapshot_id) REFERENCES attachments (id, snapshot_id),
    FOREIGN KEY (via_connection_id, snapshot_id) REFERENCES connections (id, snapshot_id),
    FOREIGN KEY (nat_rule_id, snapshot_id) REFERENCES nat_rules (id, snapshot_id)
);

-- NAT・セキュリティ
CREATE TABLE security_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    security_policy_id UUID NOT NULL,
    direction TEXT NOT NULL CHECK (direction IN ('inbound', 'outbound')),
    priority INTEGER NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('allow', 'deny')),
    protocol TEXT NOT NULL CHECK (protocol IN ('any', 'tcp', 'udp', 'icmp')),
    src_space_id UUID,
    src_cidr CIDR,
    src_ports INT4RANGE CHECK (NOT isempty(src_ports) AND src_ports <@ '[1,65536)'::int4range),
    dst_space_id UUID,
    dst_cidr CIDR,
    dst_ports INT4RANGE CHECK (NOT isempty(dst_ports) AND dst_ports <@ '[1,65536)'::int4range),
    stateful BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT,
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id),
    FOREIGN KEY (security_policy_id, snapshot_id) REFERENCES security_policies (id, snapshot_id),
    FOREIGN KEY (src_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id),
    FOREIGN KEY (dst_space_id, snapshot_id) REFERENCES address_spaces (id, snapshot_id)
);

-- UIレイアウト
CREATE TABLE diagram_layouts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id UUID NOT NULL REFERENCES snapshots (id) ON DELETE CASCADE,
    logical_key TEXT NOT NULL CHECK (logical_key ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    view_kind TEXT NOT NULL CHECK (view_kind IN ('overview', 'logical', 'ipam', 'routing', 'trace')),
    node_positions JSONB NOT NULL DEFAULT '{}'::jsonb,
    collapsed_nodes JSONB NOT NULL DEFAULT '[]'::jsonb,
    viewport JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (snapshot_id, view_kind),
    UNIQUE (snapshot_id, logical_key),
    UNIQUE (id, snapshot_id)
);

CREATE INDEX prefixes_cidr_gist_idx ON prefixes USING gist (snapshot_id, cidr inet_ops);

-- RLS
-- +goose StatementBegin
CREATE FUNCTION app_current_workspace_id() RETURNS UUID
LANGUAGE sql STABLE AS $$
    SELECT NULLIF(current_setting('app.current_workspace_id', true), '')::uuid
$$;
-- +goose StatementEnd

ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON workspaces
    USING (id = app_current_workspace_id());

ALTER TABLE workspace_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_members FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON workspace_members
    USING (workspace_id = app_current_workspace_id());

ALTER TABLE api_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON api_tokens
    USING (workspace_id = app_current_workspace_id());

ALTER TABLE snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON snapshots
    USING (workspace_id = app_current_workspace_id());

ALTER TABLE collection_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE collection_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON collection_jobs
    USING (workspace_id = app_current_workspace_id());

ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON audit_logs
    USING (workspace_id = app_current_workspace_id());

ALTER TABLE address_spaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE address_spaces FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON address_spaces
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE prefixes ENABLE ROW LEVEL SECURITY;
ALTER TABLE prefixes FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON prefixes
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE ip_addresses ENABLE ROW LEVEL SECURITY;
ALTER TABLE ip_addresses FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON ip_addresses
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE cloud_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE cloud_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON cloud_accounts
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE routing_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE routing_domains FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON routing_domains
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE networks ENABLE ROW LEVEL SECURITY;
ALTER TABLE networks FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON networks
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE network_prefixes ENABLE ROW LEVEL SECURITY;
ALTER TABLE network_prefixes FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON network_prefixes
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE network_functions ENABLE ROW LEVEL SECURITY;
ALTER TABLE network_functions FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON network_functions
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE route_tables ENABLE ROW LEVEL SECURITY;
ALTER TABLE route_tables FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON route_tables
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE nat_pools ENABLE ROW LEVEL SECURITY;
ALTER TABLE nat_pools FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON nat_pools
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE nat_pool_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE nat_pool_members FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON nat_pool_members
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE nat_policies ENABLE ROW LEVEL SECURITY;
ALTER TABLE nat_policies FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON nat_policies
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE security_policies ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_policies FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON security_policies
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON attachments
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE connections FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON connections
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE route_propagations ENABLE ROW LEVEL SECURITY;
ALTER TABLE route_propagations FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON route_propagations
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE route_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE route_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON route_entries
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE nat_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE nat_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON nat_rules
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE route_advertisements ENABLE ROW LEVEL SECURITY;
ALTER TABLE route_advertisements FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON route_advertisements
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE security_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE security_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON security_rules
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

ALTER TABLE diagram_layouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE diagram_layouts FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_scope ON diagram_layouts
    USING (snapshot_id IN (SELECT id FROM snapshots WHERE workspace_id = app_current_workspace_id()));

-- +goose Down

DROP TABLE diagram_layouts;
DROP TABLE security_rules;
DROP TABLE route_advertisements;
DROP TABLE nat_rules;
DROP TABLE route_entries;
DROP TABLE route_propagations;
DROP TABLE connections;
DROP TABLE attachments;
DROP TABLE security_policies;
DROP TABLE nat_policies;
DROP TABLE nat_pool_members;
DROP TABLE nat_pools;
DROP TABLE route_tables;
DROP TABLE network_functions;
DROP TABLE network_prefixes;
DROP TABLE networks;
DROP TABLE routing_domains;
DROP TABLE cloud_accounts;
DROP TABLE ip_addresses;
DROP TABLE prefixes;
DROP TABLE address_spaces;
DROP TABLE audit_logs;
DROP TABLE collection_jobs;
DROP TABLE snapshots;
DROP TABLE api_tokens;
DROP TABLE workspace_members;
DROP TABLE principals;
DROP TABLE workspaces;

DROP FUNCTION app_current_workspace_id();

-- 拡張は同じデータベース内の別スキーマでも共有されるため保持する。
