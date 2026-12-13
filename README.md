# Astrolis

**Astrolis**（アストロリス）は、オンプレミスおよびマルチクラウド（AWS・Azure・Google Cloud）に跨るハイブリッドネットワークを対象に、**IPAM（Network Source of Truth）を起点として重複CIDR・閉域網NAT・ルーティング・通信到達性を統合的に可視化・解析するオープンソースソフトウェア**です。

---

## 主な特徴

- **単一コンテナ ＋ PostgreSQL 構成**: Go バイナリに React フロントエンドを `embed` し、PostgreSQL のネイティブ `cidr` / `inet` 型と GiST インデックスによってアドレス管理・検索・ジョブ状態管理を完結させます。
- **Address Space と Routing Domain の分離**: IP アドレスの一意性を管理する空間境界（`AddressSpace`）と、経路選択を行うルーティング境界（`RoutingDomain`）を独立したエンティティとして扱います。
- **NAT と経路広告変換の第一級モデル**: NAT をアドレス空間間の条件付き変換関数（`NatRule`）として定義し、NAT に連動する BGP / システムルートの広告 CIDR 変化（`RouteAdvertisement`）まで表現・追跡します。
- **「接続」と「通信到達性」の明確な分離**: 物理・論理リンクの存在だけでなく、Route Table の Association / Propagation、NAT、セキュリティポリシー、設定情報の完全性に基づき 3 値（`reachable` / `unreachable` / `indeterminate`）で到達性を評価します。
- **Workspace ＋ Snapshot 二層管理**: テナント境界（`Workspace`）配下で、編集用の作業スナップショット（`working`）と、設計版（`design`）・実環境収集版（`discovered`）・変更計画版（`plan`）の不変スナップショットを管理し、`logical_key` によって世代間の構成差分を算出します。
- **内蔵 IPAM と外部データソース連携**: 内蔵 IPAM 単体での運用に加え、各クラウド API（AWS / Azure / Google Cloud）および外部 IPAM（Nautobot / NetBox）からの同期コレクタを備えます。

---

## 5つの可視化ビュー

| ビュー | 可視化対象 | 主な用途 |
| :--- | :--- | :--- |
| **1. 全体ネットワーク (`overview`)** | オンプレ拠点、クラウド環境、専用線（DX / ER / Interconnect）、VPN | 拠点・クラウド間回線の全体俯瞰 |
| **2. 論理トポロジー (`logical`)** | Cloud Account、VPC / VNet、Subnet、Attachment、TGW / Hub、Peering | 論理ネットワーク構成の閲覧・GUI 編集 |
| **3. IPAM (`ipam`)** | Address Space ごとの CIDR 階層、割当状況、空間横断の重複 CIDR・NAT 写像 | アドレス設計、重複 CIDR と NAT 変換関係の把握 |
| **4. ルーティング (`routing`)** | Route Table Association / Propagation、BGP 広告 CIDR、Next Hop | 経路分離の確認、広告漏れ・非対称経路の調査 |
| **5. 通信経路 (`trace`)** | 送信元〜宛先間のホップ別 IP/Port 遷移（NAT）、FW、3値到達性判定 | 通信可否検証、障害切り分け、変更影響分析 |

---

## リポジトリ構成

- **設計仕様書**
  - [`docs/01-architecture.md`](./docs/01-architecture.md): アプリケーション構造、インフラ構成、セキュリティ設計
  - [`docs/02-domain-and-data-model.md`](./docs/02-domain-and-data-model.md): ドメインモデル、クラウド別マッピング、ER 図、主要 SQL クエリ仕様
  - [`docs/03-ui-and-views.md`](./docs/03-ui-and-views.md): 5 ビュー投影仕様、GUI 編集と YAML 入出力の統合仕様、フロントエンドセキュリティ
  - [`docs/04-routing-and-simulation.md`](./docs/04-routing-and-simulation.md): 状態遷移型経路解析エンジン、プロバイダ別経路選択アダプター、3値到達性判定仕様
- **スキーマ・API 定義**
  - [`migrations/00001_initial_schema.sql`](./migrations/00001_initial_schema.sql): PostgreSQL スキーマ定義（`goose` マイグレーション形式）
  - [`schemas/topology.schema.json`](./schemas/topology.schema.json): 宣言的トポロジー YAML/JSON の JSON Schema（Draft 2020-12）
  - [`api/openapi.yaml`](./api/openapi.yaml): Backend REST API 仕様（OpenAPI 3.1.0）
  - [`examples/hybrid-overlapping-nat.yaml`](./examples/hybrid-overlapping-nat.yaml): ハイブリッドクラウド・重複 CIDR・Twice NAT リファレンス構成定義
- **検証ツール**
  - [`scripts/verify-schemas.sh`](./scripts/verify-schemas.sh): PostgreSQL DDL・クエリ・JSON Schema・OpenAPI 一括検証スクリプト

---

## スキーマ検証の実行方法

ローカルの PostgreSQL（`127.0.0.1` バインド）と Python 3 環境を用いて、全スキーマと主要クエリの整合性を検証できます。

```bash
# 127.0.0.1 限定バインドで検証用 PostgreSQL を起動
docker run -d --name astrolis-pg-verify \
  -p 127.0.0.1:55432:5432 \
  -e POSTGRES_USER=astrolis_test \
  -e POSTGRES_PASSWORD=astrolis_ephemeral_test_pw \
  -e POSTGRES_DB=astrolis_verify \
  postgres:17-alpine

# スキーマ・クエリ・YAML・OpenAPI の一括検証（ホストに psql が無い場合も PSQL_CONTAINER 指定で実行可能）
REQUIRE_DB=1 \
PSQL_CONTAINER=astrolis-pg-verify \
DATABASE_URL="postgres://astrolis_test:astrolis_ephemeral_test_pw@127.0.0.1:55432/astrolis_verify?sslmode=disable" \
  bash scripts/verify-schemas.sh

# コンテナの削除
docker rm -f astrolis-pg-verify
```

---

## ライセンス

[Apache License 2.0](./LICENSE)
