# 02. ドメインモデル・データモデル設計書

本ドキュメントでは、Astrolis のドメインモデルおよび PostgreSQL データベーススキーマ（`migrations/00001_initial_schema.sql`）の設計仕様を定義します。

---

## 1. コアドメインモデル仕様

### 1.1 Workspace と Snapshot の二層構造

すべてのネットワーク構成エンティティは特定の **`Snapshot`** に所属し、すべての `Snapshot` は特定の **`Workspace`** に所属します。

- **Workspace**: 組織・案件・環境グループを分離するテナント境界であり、RBAC および PostgreSQL Row Level Security (RLS) の適用単位です。
- **Snapshot**: ある時点・目的におけるネットワーク全体の構成状態です。
  - `working`: GUI エディタおよび REST API から更新される編集用スナップショット。
  - `design`: 確定した設計状態を表す不変（immutable）スナップショット。
  - `discovered`: `astrolis collect` がクラウド API やオンプレミス機器から収集した実環境スナップショット。
  - `plan`: Terraform Plan や変更定義 YAML から生成した変更検証用スナップショット。
- **`logical_key` による世代間同一性**:
  - 各エンティティは DB 主キー（`UUID`）とは別に `(snapshot_id, logical_key)` の一意キー（例: `aws-prod`, `vpc-app`, `att-tgw-app`, `nat-onprem-twice`）を持ちます。
  - 2 つの Snapshot 間で `logical_key` を突合することで、リソースの追加・削除・属性ドリフトを決定的に算出します。
- **複合外部キーによるスナップショット境界保証**:
  - スナップショット内リソース間の参照はすべて `FOREIGN KEY (target_id, snapshot_id) REFERENCES targets(id, snapshot_id)` の複合外部キーで制約し、異なる Snapshot 間の誤参照をデータベース層で防止します。

### 1.2 Address Space（アドレス空間）と Routing Domain（経路境界）

- **`AddressSpace`**: IP アドレスと CIDR の一意性が保証される独立空間です。
  - 例：`onprem-prod`（`10.0.0.0/16`）、`aws-prod`（`10.0.0.0/16`）、`transit`（`172.16.0.0/12`）。
  - Astrolis におけるすべての IP / CIDR は **`(address_space_id, cidr/inet)` の組** で識別されます。
- **`RoutingDomain`**: 経路選択の論理境界（VRF、VPC ルーティング空間、Transit Gateway ルーティング空間、Virtual WAN Hub 等）です。
  - 1 つの `AddressSpace` 内に複数の `RoutingDomain` および複数の `RouteTable` を保持できます。

### 1.3 Attachment（接続端点）モデル

`Network`（VPC / VNet / Subnet / VLAN）と `NetworkFunction`（Transit Gateway / Virtual WAN Hub / NCC Hub / VPN Gateway / NAT Gateway / Firewall 等）の接続端点は、第一級エンティティ **`Attachment`** として定義します。

- **Association と Propagation の分離**: Attachment が参照するルートテーブル（`associated_route_table_id`）と、Attachment の背後経路を伝播させる先の中間テーブル（`route_propagations`）を分離して保持します。
- **境界ポリシー適用点**: Attachment 単位でインバウンド／アウトバウンドの `NatPolicy`、`SecurityPolicy`、および経路の `import_policy` / `export_policy` を関連付けます。

### 1.4 NAT 変換関数（`NatRule`）

`NatRule` は、一致条件（送信元空間・CIDR・ポート、宛先空間・CIDR・ポート、プロトコル、Next Hop 条件）に対するアドレス空間および CIDR/IP/Port の変換アクションを優先度順に定義します。送信元変換（SNAT 系カラム）と宛先変換（DNAT 系カラム）を独立して持つことで、片方向変換と双方向変換（Twice NAT）を統一的に表現します。

| `mode` 値 | 変換仕様 | 代表的な対象構成 |
| :--- | :--- | :--- |
| `static_host` | 単一ホスト IP 同士の固定 `1:1` 変換 | EIP / Public IP 1:1 割当、公開サーバ DNAT |
| `static_prefix` | CIDR ブロック同士の `1:1` 変換（`preserve_host_bits = true` でホスト部オフセットを維持） | AWS TGW 1:1 NAT、Azure VPN NAT、閉域網 CIDR 変換 |
| `dynamic_pool` | `NatPool` に属するアドレス範囲からの動的割当 | オンプレ FW Dynamic NAT、クラウド NAT アドレスプール |
| `masquerade` | 単一 IP または Attachment 代表アドレスへの多対 1 変換（NAPT / PAT） | AWS Public/Private NAT GW、Azure NAT GW、GCP Cloud NAT |
| `port_translation` | ポート番号・ポート範囲の変換 | L4 ポートフォワーディング |
| `twice_nat` | 送信元（SNAT）と宛先（DNAT）の双方を同時変換 | 重複 CIDR 拠点間の相互アドレス空間変換 |
| `identity` | 条件一致時に後続 NAT ルールの適用を除外（変換なし） | 特定宛先向け NAT Exemption（No-NAT） |

### 1.5 IPAM Prefix・経路エントリ・経路広告の分離

- **`prefixes`（IPAM 台帳）**: 各 `AddressSpace` 内で管理・割当される CIDR 階層です。デフォルトルート（`0.0.0.0/0`）や外部学習経路は `prefixes` には格納しません。
- **`route_entries`（転送エントリ）**: 各 `RouteTable` が保持する宛先 CIDR と Next Hop（Attachment / NetworkFunction / Connection / IP / Local / Internet / Blackhole）の定義です。
- **`route_advertisements`（経路広告）**: ある空間の実 Prefix（`origin_space_id`, `origin_prefix`）が、Attachment / Connection および `NatRule` を介して隣接空間へどの CIDR（`advertised_space_id`, `advertised_prefix`）として広告されるかを保持します。

---

## 2. マルチクラウド・オンプレミス概念マッピング

各プロバイダのリソースは、正規化カラムとプロバイダ固有属性 `properties JSONB` にマッピングします。

| Astrolis エンティティ | AWS | Azure | Google Cloud | オンプレミス |
| :--- | :--- | :--- | :--- | :--- |
| `CloudAccount` | AWS Account | Subscription | GCP Project | データセンター / 拠点グループ |
| `Network` (親) | VPC | VNet | VPC Network | 拠点 LAN / L2 ドメイン |
| `Network` (子) | Subnet | Subnet | Subnetwork | VLAN / セグメント |
| `RoutingDomain` | VPC Routing / TGW Domain | VNet / Virtual WAN Hub Domain | VPC Routing / NCC Hub | VRF / Global Routing |
| `NetworkFunction` (`transit_hub`) | Transit Gateway | Virtual WAN Hub | Network Connectivity Center Hub | コアルータ / MPLS PE |
| `NetworkFunction` (`nat_gateway`) | Public / Private NAT GW | Azure NAT Gateway | Cloud NAT (Public/Private/Hybrid) | FW / ルータ NAT 機能 |
| `NetworkFunction` (`vpn_gateway`) | VGW / TGW VPN | VPN Gateway (NAT 対応) | HA VPN Gateway | VPN ルータ / FW |
| `NetworkFunction` (`service_endpoint`) | VPC Endpoint (PrivateLink) | Private Endpoint | Private Service Connect (PSC) | VIP / サービスアプライアンス |
| `Attachment` | TGW Attachment / ENI 接続点 | VNet Peering Link / Hub Connection | NCC Spoke / VLAN Attachment | ルータ I/F・Subinterface |
| `Connection` | Site-to-Site VPN / DX VIF / Peering | VPN Connection / ExpressRoute / Peering | Cloud VPN Tunnel / Interconnect / Peering | 専用線・IPsec トンネル・物理幹線 |

---

## 3. エンティティ関連図（ER 図）

```mermaid
erDiagram
    WORKSPACES ||--o{ WORKSPACE_MEMBERS : "RBAC"
    WORKSPACES ||--o{ API_TOKENS : "issues"
    WORKSPACES ||--o{ SNAPSHOTS : "versions"
    WORKSPACES ||--o{ COLLECTION_JOBS : "tracks"
    WORKSPACES ||--o{ AUDIT_LOGS : "records"

    PRINCIPALS ||--o{ WORKSPACE_MEMBERS : "belongs_to"

    SNAPSHOTS ||--o{ ADDRESS_SPACES : "contains"
    SNAPSHOTS ||--o{ ROUTING_DOMAINS : "contains"
    SNAPSHOTS ||--o{ CLOUD_ACCOUNTS : "contains"
    SNAPSHOTS ||--o{ NETWORKS : "contains"
    SNAPSHOTS ||--o{ NETWORK_FUNCTIONS : "contains"
    SNAPSHOTS ||--o{ ATTACHMENTS : "contains"
    SNAPSHOTS ||--o{ CONNECTIONS : "contains"
    SNAPSHOTS ||--o{ NAT_POLICIES : "contains"
    SNAPSHOTS ||--o{ SECURITY_POLICIES : "contains"
    SNAPSHOTS ||--o{ DIAGRAM_LAYOUTS : "stores_ui"

    ADDRESS_SPACES ||--o{ PREFIXES : "allocates"
    PREFIXES ||--o{ PREFIXES : "parent_of"
    PREFIXES ||--o{ IP_ADDRESSES : "assigns"
    NETWORKS ||--o{ NETWORK_PREFIXES : "uses"
    PREFIXES ||--o{ NETWORK_PREFIXES : "bound_to"

    ROUTING_DOMAINS ||--o{ ROUTE_TABLES : "manages"
    ROUTE_TABLES ||--o{ ROUTE_ENTRIES : "defines"
    ROUTE_TABLES ||--o{ ROUTE_PROPAGATIONS : "propagates_into"
    ATTACHMENTS ||--o{ ROUTE_PROPAGATIONS : "propagates_from"

    NETWORKS ||--o{ ATTACHMENTS : "attaches"
    NETWORK_FUNCTIONS ||--o{ ATTACHMENTS : "hosts"
    ATTACHMENTS ||--o{ CONNECTIONS : "source_or_target"

    ADDRESS_SPACES ||--o{ NAT_POOLS : "scopes"
    NAT_POOLS ||--o{ NAT_POOL_MEMBERS : "includes"
    NAT_POLICIES ||--o{ NAT_RULES : "evaluates"
    NAT_RULES ||--o{ ROUTE_ADVERTISEMENTS : "rewrites"

    SECURITY_POLICIES ||--o{ SECURITY_RULES : "evaluates"
```

---

## 4. 主要 SQL クエリ仕様

### 4.1 異なる Address Space 間の重複・包含 CIDR 検出

GiST インデックス（`inet_ops`）の `&&` 演算子（包含または一致）を用いて空間横断のアドレス重複を抽出します。

```sql
-- 同一スナップショット内で、異なるアドレス空間同士で重複（包含・一致）している Prefix ペアを検出する
SELECT
    as1.logical_key AS space_a,
    p1.cidr         AS cidr_a,
    as2.logical_key AS space_b,
    p2.cidr         AS cidr_b
FROM prefixes p1
JOIN prefixes p2
  ON p1.snapshot_id = p2.snapshot_id
 AND p1.address_space_id < p2.address_space_id
 AND p1.cidr && p2.cidr
JOIN address_spaces as1 ON as1.id = p1.address_space_id
JOIN address_spaces as2 ON as2.id = p2.address_space_id
WHERE p1.snapshot_id = $1;
```

### 4.2 指定 IP アドレスの Static Prefix NAT 変換アドレス算出

`preserve_host_bits = true` の CIDR 変換ルールに対して、PostgreSQL の `inet` オフセット演算により変換後 IP アドレスを算出します。

```sql
-- 送信元空間の IP ($2::inet, 例 '10.0.1.25') にマッチする static_prefix / twice_nat ルールから変換後 IP を算出する
SELECT
    nr.logical_key,
    src_sp.logical_key AS original_space,
    $2::inet           AS original_ip,
    xl_sp.logical_key  AS translated_space,
    -- 変換先ネットワークアドレス + (入力IPのホスト部オフセット)
    network(nr.translate_src_cidr) + ($2::inet - network(nr.match_src_cidr)) AS translated_ip
FROM nat_rules nr
JOIN address_spaces src_sp ON src_sp.id = nr.match_src_space_id
JOIN address_spaces xl_sp  ON xl_sp.id  = nr.translate_src_space_id
WHERE nr.snapshot_id = $1
  AND nr.mode IN ('static_prefix', 'twice_nat')
  AND nr.preserve_host_bits = TRUE
  AND masklen(nr.match_src_cidr) = masklen(nr.translate_src_cidr)
  AND $2::inet <<= nr.match_src_cidr;
```

### 4.3 Snapshot 間の構成ドリフト（差分）抽出

`logical_key` を突合キーとした `FULL OUTER JOIN` により、2 つの Snapshot 間の追加・欠落・属性変更を抽出します。

```sql
-- 基準スナップショット($1)と比較対象スナップショット($2)の Prefix 差分を抽出する
SELECT
    COALESCE(d.logical_key, a.logical_key) AS logical_key,
    CASE
        WHEN a.id IS NULL THEN 'missing_in_actual'
        WHEN d.id IS NULL THEN 'unmanaged_in_actual'
        WHEN d.cidr <> a.cidr OR d.status <> a.status THEN 'drifted'
        ELSE 'matched'
    END AS diff_status,
    d.cidr AS design_cidr,
    a.cidr AS actual_cidr
FROM (SELECT * FROM prefixes WHERE snapshot_id = $1) d
FULL OUTER JOIN (SELECT * FROM prefixes WHERE snapshot_id = $2) a
  ON d.logical_key = a.logical_key
WHERE d.id IS NULL
   OR a.id IS NULL
   OR d.cidr <> a.cidr
   OR d.status <> a.status;
```
