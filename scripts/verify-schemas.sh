#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")/.."

python3 - <<'PY'
import json
import re
from copy import deepcopy
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator, ValidationError

schema_path = Path("schemas/topology.schema.json").resolve()
api_path = Path("api/openapi.yaml").resolve()
schema = json.loads(schema_path.read_text())
sample = yaml.safe_load(Path("examples/hybrid-overlapping-nat.yaml").read_text())
assert schema["$schema"] == "https://json-schema.org/draft/2020-12/schema"
Draft202012Validator.check_schema(schema)
validator = Draft202012Validator(schema)
validator.validate(sample)
# 構成例では論理キーで関連を復元でき、参照先も同じスナップショットに含まれる。
spec = sample["spec"]
targets = {
    "addressSpaceRef": "addressSpaces", "parentRef": "prefixes", "prefixRef": "prefixes",
    "prefixRefs": "prefixes", "cloudAccountRef": "cloudAccounts", "routingDomainRef": "routingDomains",
    "defaultRoutingDomainRef": "routingDomains", "networkRef": "networks",
    "networkFunctionRef": "networkFunctions", "associatedRouteTableRef": "routeTables",
    "propagateTo": "routeTables", "nextHopAttachmentRef": "attachments",
    "sourceAttachmentRef": "attachments", "targetAttachmentRef": "attachments",
    "viaAttachmentRef": "attachments", "viaConnectionRef": "connections",
    "outboundNatPolicyRef": "natPolicies", "securityPolicyRef": "securityPolicies",
    "translateSrcPoolRef": "natPools", "natRuleRef": "natRules",
}
keys = {group: {row["logicalKey"] for row in rows} for group, rows in spec.items()}
keys["natRules"] = {rule["logicalKey"] for policy in spec["natPolicies"] for rule in policy["rules"]}

def check_links(value):
    if isinstance(value, list):
        for item in value:
            check_links(item)
    elif isinstance(value, dict):
        for field, item in value.items():
            group = "addressSpaces" if field.endswith("SpaceRef") else targets.get(field)
            if group:
                references = item if isinstance(item, list) else [item]
                assert all(key in keys[group] for key in references), f"参照先が存在しません（{field}）"
            else:
                check_links(item)

check_links(spec)
for group, rows in spec.items():
    assert len(keys[group]) == len(rows), f"論理キーが重複しています（{group}）"
for field, value in [("undeclared", True), ("cidr", "999.0.0.0/99"), ("logicalKey", "Bad Key")]:
    invalid = deepcopy(sample)
    invalid["spec"]["prefixes"][0][field] = value
    try:
        validator.validate(invalid)
    except ValidationError:
        continue
    raise ValueError(f"不正なフィールドを受理しました（{field}）")
print("トポロジーのメタスキーマ、構成例、異常系3件を検証しました。")

api = yaml.safe_load(api_path.read_text())
documents = {api_path: api, schema_path: schema}

def walk(value, source):
    if isinstance(value, list):
        for item in value:
            walk(item, source)
    elif isinstance(value, dict):
        if "$ref" in value:
            file, _, fragment = value["$ref"].partition("#")
            target = documents[(source.parent / file).resolve() if file else source]
            if fragment:
                assert fragment.startswith("/")
                for key in fragment[1:].split("/"):
                    target = target[key.replace("~1", "/").replace("~0", "~")]
        for item in value.values():
            walk(item, source)

for path, document in documents.items():
    walk(document, path)
assert api["openapi"] == "3.1.0" and api["info"]["title"] and api["info"]["version"]
assert api["paths"] and api["components"]["schemas"]
for component in api["components"]["schemas"].values():
    Draft202012Validator.check_schema(component)
for path, item in api["paths"].items():
    assert path.startswith("/") and item.keys() - {"parameters"}
    for method, operation in item.items():
        if method == "parameters":
            continue
        assert method in {"get", "post", "put", "patch", "delete"}
        parameters = item.get("parameters", []) + operation.get("parameters", [])
        expected = set(re.findall(r"{([^}]+)}", path))
        assert expected == {p["name"] for p in parameters if p["in"] == "path" and p["required"]}
        assert operation["summary"] and operation["responses"]
        for code, response in operation["responses"].items():
            assert re.fullmatch(r"[1-5][0-9]{2}", code) and ("$ref" in response or response["description"])
        if path != "/healthz":
            assert {"401", "403", "429"} <= operation["responses"].keys()
            for alternative in operation.get("security", api["security"]):
                assert alternative and alternative.keys() <= api["components"]["securitySchemes"].keys()
                if method != "get" and "cookieSession" in alternative:
                    assert "csrfToken" in alternative
try:
    from openapi_spec_validator import validate
except ModuleNotFoundError as exc:
    if exc.name != "openapi_spec_validator":
        raise
    print("OpenAPI の構造、参照、コンポーネントを検証しました（追加検証器は未導入）。")
else:
    validate(api, base_uri=api_path.as_uri())
    print("OpenAPI の構造、参照、コンポーネントと仕様適合性を検証しました。")
PY

if [[ -z "${DATABASE_URL:-}" ]]; then
    if [[ "${REQUIRE_DB:-0}" == 1 ]]; then
        echo 'DB 検証には DATABASE_URL が必要です。' >&2
        exit 1
    fi
    echo 'DATABASE_URL 未設定のため DB 検証を省略しました。'
    exit 0
fi

python3 - <<'PY'
import os
import re
import subprocess
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlsplit
migration = Path("migrations/00001_initial_schema.sql").read_text()
up, down = re.fullmatch(r"-- \+goose Up\n(.*?)^-- \+goose Down\n(.*)", migration, re.S | re.M).groups()
# 設計書の SQL 本文をそのまま使い、引数と結果列の型だけを与える。
docs = Path("docs/02-domain-and-data-model.md").read_text().split("### 4.1 ", 1)[1]
queries = re.findall(r"```sql\n(.*?)\n```", docs, re.S)
contracts = [
    ("overlaps(uuid)", "space_a text, cidr_a cidr, space_b text, cidr_b cidr"),
    ("aliases(uuid, inet)", "logical_key text, original_space text, original_ip inet, translated_space text, translated_ip inet"),
    ("drift(uuid, uuid)", "logical_key text, diff_status text, design_cidr cidr, actual_cidr cidr"),
]
assert len(contracts) == len(queries)
queries_sql = "\n".join(
    f"CREATE FUNCTION pg_temp.{name} RETURNS TABLE ({cols}) LANGUAGE sql AS $$\n{query}\n$$;"
    for (name, cols), query in zip(contracts, queries)
)

# 全工程を専用スキーマ内の単一トランザクションで行い、検証データとロールを巻き戻す。
sql = r"""
BEGIN;
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;
CREATE SCHEMA astrolis_schema_verification;
SET LOCAL search_path = astrolis_schema_verification, public;
{up}
{queries}
DO $$
DECLARE
    ws_a uuid := gen_random_uuid();
    ws_b uuid := gen_random_uuid();
    design uuid;
    actual uuid;
    aws uuid;
    dc uuid;
    transit uuid;
    other_space uuid;
    policy uuid;
    nat uuid;
    hub uuid;
    domain_id uuid;
    rt uuid;
    att uuid;
    net uuid;
    dc_prefix uuid;
BEGIN
    PERFORM set_config('app.current_workspace_id', ws_b::text, true);
    INSERT INTO workspaces (id,slug,name) VALUES (ws_b,'ws-b','別組織');
    INSERT INTO snapshots (workspace_id,name,kind) VALUES (ws_b,'別組織の設計','design');
    PERFORM set_config('app.current_workspace_id', ws_a::text, true);
    INSERT INTO workspaces (id,slug,name) VALUES (ws_a,'ws-a','設計');
    INSERT INTO snapshots (workspace_id,name,kind) VALUES (ws_a,'snap-design','design') RETURNING id INTO design;
    INSERT INTO snapshots (workspace_id,name,kind) VALUES (ws_a,'snap-actual','discovered') RETURNING id INTO actual;
    INSERT INTO address_spaces (snapshot_id,logical_key,name) VALUES (design,'aws-prod','本番') RETURNING id INTO aws;
    INSERT INTO address_spaces (snapshot_id,logical_key,name) VALUES (design,'onprem-prod','東京') RETURNING id INTO dc;
    INSERT INTO address_spaces (snapshot_id,logical_key,name) VALUES (design,'transit','中継') RETURNING id INTO transit;
    INSERT INTO address_spaces (snapshot_id,logical_key,name) VALUES (actual,'aws-prod','収集') RETURNING id INTO other_space;
    INSERT INTO prefixes (snapshot_id,address_space_id,logical_key,cidr,role,status) VALUES
        (design,aws,'aws-range','10.0.0.0/16','vpc_block','active'),
        (design,transit,'aws-alias','172.16.0.0/16','nat_pool','active'),
        (design,transit,'dc-alias','172.20.0.0/16','nat_pool','active'),
        (actual,other_space,'aws-range','10.0.0.0/17','vpc_block','active');
    INSERT INTO prefixes (snapshot_id,address_space_id,logical_key,cidr,role,status)
        VALUES (design,dc,'dc-range','10.0.0.0/16','container','active') RETURNING id INTO dc_prefix;
    BEGIN
        INSERT INTO prefixes (snapshot_id,address_space_id,logical_key,cidr,role,status)
            VALUES (design,aws,'duplicate','10.0.0.0/16','container','active');
        RAISE EXCEPTION '同じ空間の重複 CIDR を受理';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    INSERT INTO nat_policies (snapshot_id,logical_key,name) VALUES (design,'boundary','境界') RETURNING id INTO policy;
    INSERT INTO nat_rules (snapshot_id,nat_policy_id,logical_key,priority,mode,match_src_space_id,match_src_cidr,
                           translate_src_space_id,translate_src_cidr,preserve_host_bits)
        VALUES (design,policy,'aws-static',10,'static_prefix',aws,'10.0.0.0/16',transit,'172.16.0.0/16',true);
    INSERT INTO nat_rules (snapshot_id,nat_policy_id,logical_key,priority,mode,match_src_space_id,match_src_cidr,
                           translate_src_space_id,translate_src_cidr,match_dst_space_id,match_dst_cidr,
                           translate_dst_space_id,translate_dst_cidr,preserve_host_bits)
        VALUES (design,policy,'dc-twice',20,'twice_nat',dc,'10.0.0.0/16',transit,'172.20.0.0/16',
                transit,'172.16.0.0/16',aws,'10.0.0.0/16',true) RETURNING id INTO nat;
    INSERT INTO routing_domains (snapshot_id,logical_key,name,kind) VALUES (design,'hub','中継','transit_hub') RETURNING id INTO domain_id;
    INSERT INTO network_functions (snapshot_id,logical_key,name,kind,provider,routing_domain_id)
        VALUES (design,'tgw','本番中継','transit_hub','aws',domain_id) RETURNING id INTO hub;
    INSERT INTO route_tables (snapshot_id,routing_domain_id,logical_key,name,kind)
        VALUES (design,domain_id,'rt-prod','本番経路表','transit_gateway') RETURNING id INTO rt;
    INSERT INTO attachments (snapshot_id,logical_key,name,kind,network_function_id,associated_route_table_id,status)
        VALUES (design,'vpn','閉域接続','tgw_vpn',hub,rt,'active') RETURNING id INTO att;
    INSERT INTO route_advertisements (snapshot_id,logical_key,origin_space_id,origin_prefix,advertised_space_id,
                                      advertised_prefix,via_attachment_id,protocol,nat_rule_id,status)
        VALUES (design,'dc-bgp',dc,'10.0.0.0/16',transit,'172.20.0.0/16',att,'bgp',nat,'active');
    IF (SELECT count(*) FROM pg_temp.overlaps(design)) <> 1 OR NOT EXISTS (
        SELECT FROM pg_temp.overlaps(design) WHERE space_a IN ('onprem-prod','aws-prod')
        AND space_b IN ('onprem-prod','aws-prod') AND cidr_a = '10.0.0.0/16' AND cidr_b = cidr_a
    ) THEN RAISE EXCEPTION '空間間の重複検出が不一致'; END IF;
    IF NOT EXISTS (SELECT FROM pg_temp.aliases(design,'10.0.1.25') WHERE original_space='aws-prod'
                   AND translated_space='transit' AND host(translated_ip)='172.16.1.25')
    THEN RAISE EXCEPTION '静的 NAT の別名が不一致'; END IF;
    IF (SELECT count(*) FROM pg_temp.drift(design,actual)) <> 4 OR NOT EXISTS (
        SELECT FROM pg_temp.drift(design,actual) WHERE logical_key='aws-range' AND diff_status='drifted'
        AND design_cidr='10.0.0.0/16' AND actual_cidr='10.0.0.0/17')
    THEN RAISE EXCEPTION '世代間の差分が不一致'; END IF;
    BEGIN
        INSERT INTO prefixes (snapshot_id,address_space_id,logical_key,cidr,role,status)
            VALUES (design,other_space,'invalid','10.0.0.0/16','container','active');
        RAISE EXCEPTION '異なる世代の空間を受理';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    INSERT INTO networks (snapshot_id,address_space_id,logical_key,name,kind)
        VALUES (design,aws,'vpc','本番','vpc') RETURNING id INTO net;
    BEGIN
        INSERT INTO network_prefixes (snapshot_id,address_space_id,network_id,prefix_id)
            VALUES (design,aws,net,dc_prefix);
        RAISE EXCEPTION '異なる空間のプレフィックスを受理';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
END $$;
CREATE ROLE astrolis_schema_verifier NOLOGIN NOSUPERUSER NOBYPASSRLS;
GRANT astrolis_schema_verifier TO CURRENT_USER;
GRANT USAGE ON SCHEMA astrolis_schema_verification TO astrolis_schema_verifier;
GRANT SELECT ON workspaces, snapshots TO astrolis_schema_verifier;
SET LOCAL ROLE astrolis_schema_verifier;
DO $$
BEGIN
    IF (SELECT count(*) FROM workspaces) <> 1 OR NOT EXISTS (SELECT FROM workspaces WHERE slug='ws-a')
       OR (SELECT count(*) FROM snapshots) <> 2 OR EXISTS (
           SELECT FROM snapshots WHERE workspace_id <> app_current_workspace_id())
    THEN RAISE EXCEPTION 'ワークスペースの分離に失敗'; END IF;
END $$;
SELECT set_config('app.current_workspace_id', '', true);
DO $$
BEGIN
    IF EXISTS (SELECT FROM workspaces) OR EXISTS (SELECT FROM snapshots)
    THEN RAISE EXCEPTION 'ワークスペース未設定時に行を参照できました'; END IF;
END $$;
RESET ROLE;
{down}
DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_tables WHERE schemaname=current_schema())
       OR to_regprocedure('astrolis_schema_verification.app_current_workspace_id()') IS NOT NULL
    THEN RAISE EXCEPTION 'マイグレーションの削除が不完全'; END IF;
END $$;
{up}
ROLLBACK;
""".replace("{up}", up).replace("{down}", down).replace("{queries}", queries_sql)
try:
    host_psql = subprocess.run(["psql", "--version"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0
except FileNotFoundError:
    host_psql = False
if not host_psql and os.environ.get("PSQL_CONTAINER"):
    command = ["docker", "exec", "-i", os.environ["PSQL_CONTAINER"], "psql", "-U",
               os.environ.get("POSTGRES_USER") or "astrolis_test", "-d",
               os.environ.get("POSTGRES_DB") or "astrolis_verify", "-X", "-q", "-v", "ON_ERROR_STOP=1"]
    env = None
else:
    command = ["psql", "-X", "-q", "-v", "ON_ERROR_STOP=1"]
    url = urlsplit(os.environ["DATABASE_URL"])
    query = parse_qs(url.query)
    env = {
        **os.environ,
        "PGHOST": unquote(url.hostname or ""),
        "PGPORT": str(url.port or 5432),
        "PGUSER": unquote(url.username or ""),
        "PGPASSWORD": unquote(url.password or ""),
        "PGDATABASE": unquote(url.path.lstrip("/")),
    }
    if "sslmode" in query:
        env["PGSSLMODE"] = query["sslmode"][0]
subprocess.run(command, input=sql, text=True, check=True, env=env)
PY
echo 'DB 制約、設計書の SQL、テナント分離、再構築を検証しました。'
