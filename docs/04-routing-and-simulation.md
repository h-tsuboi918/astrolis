# 04. 経路解析・Packet Trace エンジン設計書

本ドキュメントでは、送信元から宛先までの通信到達性とアドレス変換推移を解析する状態遷移型エンジン（`internal/simulation`）の設計仕様を定義します。

---

## 1. 状態空間探索モデルの概要

Astrolis の経路解析エンジンは、対象 Snapshot のトポロジー・ルートテーブル・NAT ポリシー・セキュリティポリシーを PostgreSQL からインメモリへロードし、**不変のパケット状態（`PacketState`）を入力として次ホップへの遷移候補群（`[]Transition`）を評価する状態空間探索**を実行します。

本モデルは以下のネットワーク挙動を扱います。

1. **ホップ単位のアドレス空間・IP・ポート遷移**:
   - 境界での SNAT / DNAT / Twice NAT により、次ホップ以降の経路選択キーとなる送信元・宛先の `AddressSpace`、IP/CIDR、ポート番号が動的に変化します。
2. **流入 Attachment に応じた経路テーブル選択**:
   - Transit Gateway 等のマルチテナントハブにおいて、流入元の `Attachment` に関連付けられた `RouteTable`（Association）に基づき次ホップを決定します。
3. **復路（Return Path）とステートフル整合性**:
   - 往路の到達だけでなく、復路のルーティングおよびステートフル NAT / Firewall セッションの対称性を検証します。
4. **情報完全性に基づく 3 値判定**:
   - 経路やポリシーの未収集状態を区別し、`reachable`（到達可能）・`unreachable`（到達不能）・`indeterminate`（情報不足により判定不能）の 3 値で結果を返します。

---

## 2. コアデータ構造と評価インターフェース

```go
package simulation

import (
	"context"
	"net/netip"

	"github.com/google/uuid"
)

// ReachabilityStatus は到達性判定の3値結果を表す。
type ReachabilityStatus string

const (
	// StatusReachable は往路・復路ともに経路および既知ポリシーで許可が確認された状態。
	StatusReachable ReachabilityStatus = "reachable"
	// StatusUnreachable は経路欠落（Blackhole/No Route）または明示的 Deny により到達不能な状態。
	StatusUnreachable ReachabilityStatus = "unreachable"
	// StatusIndeterminate は未収集の FW ルールや動的外部経路など情報不足により断定できない状態。
	StatusIndeterminate ReachabilityStatus = "indeterminate"
)

// PacketState はあるホップ時点におけるパケットの論理状態を表す値オブジェクト。
type PacketState struct {
	RoutingDomainID uuid.UUID
	AttachmentID    *uuid.UUID
	NetworkID       *uuid.UUID

	SrcSpaceID uuid.UUID
	SrcPrefix  netip.Prefix // 単一ホスト(/32, /128)または動的NATプール候補範囲
	SrcPort    uint16

	DstSpaceID uuid.UUID
	DstAddr    netip.Addr
	DstPort    uint16

	Protocol uint8 // TCP=6, UDP=17, ICMP=1 等
}

// Transition は1ホップの評価結果（次状態、適用されたルート・NAT・FW判定）を表す。
type Transition struct {
	NextState        PacketState
	AppliedRouteID   *uuid.UUID
	AppliedNatRuleID *uuid.UUID
	AppliedSecRuleID *uuid.UUID
	Status           ReachabilityStatus
	Reason           string // 判定根拠メッセージ
}

// HopEvaluator は各ネットワーク機能やプロバイダ固有ルーティングを評価するインターフェース。
type HopEvaluator interface {
	Evaluate(ctx context.Context, state PacketState) ([]Transition, error)
}
```

### 複数遷移（`[]Transition`）の分岐条件

- **ECMP（等コストマルチパス）**: 同一優先度の複数 Next Hop（冗長 VPN トンネル等）へ分岐する全経路を並列に評価します。
- **Dynamic NAT Pool**: セッション単位で単一 IP が事前確定しない `dynamic_pool` NAT では、Pool メンバー CIDR を候補範囲（`SrcPrefix`）として次ホップへ伝播させます。

---

## 3. ホップ評価パイプラインとプロバイダ別アダプター

各ホップの評価は以下の順序で実行し、経路選択フェーズにはプロバイダ別の `RouteSelector` アダプターを適用します。

```mermaid
sequenceDiagram
    participant Engine as "Trace Engine"
    participant InSec as "Inbound Policy / NAT"
    participant Selector as "Provider RouteSelector"
    participant OutSec as "Outbound NAT / Policy"

    Engine->>InSec: "流入 Attachment の DNAT / Inbound SG・NSG・FW 評価"
    InSec-->>Engine: "変換後 PacketState (または Unreachable / Indeterminate)"
    Engine->>Selector: "プロバイダ別 RouteSelector で宛先経路を選択"
    Selector-->>Engine: "Next Hop 候補群 (Attachment / Connection / Endpoint)"
    Engine->>OutSec: "流出境界の SNAT / Twice NAT / Outbound FW 評価"
    OutSec-->>Engine: "次ホップの PacketState 配列 ([]Transition)"
```

### プロバイダ別 `RouteSelector` 仕様

| アダプター | 経路選択・変換評価規則 |
| :--- | :--- |
| **AWS Adapter** | Subnet 明示関連付け RT / Main RT 解決、VPC Local Route 優先、Prefix List 解決、TGW Attachment `associated_route_table_id` による経路分離、TGW 1:1 NAT、Gateway/Interface VPC Endpoint 経路捕捉 |
| **Azure Adapter** | Longest Prefix Match → UDR > BGP > System Route の優先順位、Virtual WAN Hub ルーティング、VPN Gateway NAT 連動 BGP 経路変換、Private Endpoint `/32` 優先ルート |
| **GCP Adapter** | Policy-based Routes（送信元・プロトコル条件付きルート）の最優先評価、VPC 動的ルーティング、Private / Hybrid NAT の Next Hop 条件評価、Private Service Connect (PSC) エンドポイント転送 |
| **On-Prem Adapter** | VRF（`RoutingDomain`）分離、PBR（`match_condition`）、Longest Prefix Match → Administrative Distance → Metric の選択順序、VRF ルートリーク、Twice NAT |

---

## 4. 復路検証とバウンデッド探索制御

### 4.1 ステートフルセッション折り返しと復路検証

1. 往路で通過した `stateful = true` の `NatRule` および `SecurityPolicy` の逆変換・許可エントリを探索ブランチごとの `SessionContext` に記録します。
2. 宛先到達時点の `(DstAddr, DstPort)` と変換後 `(SrcPrefix, SrcPort)` を反転させた復路パケットを生成し、復路のルートテーブルに沿って逆方向へ評価します。
3. 往路と同一のステートフル境界を通過する場合は `SessionContext` の逆変換・許可を適用し、異なる境界へ迂回する非対称経路ではステートレス設定でない限り `unreachable`（非対称経路によるステートフル破棄）と判定します。

### 4.2 ループ検出・探索上限・情報不足伝播

- **ループ検出**: 探索ブランチごとに訪問済み状態キー `(RoutingDomainID, AttachmentID, SrcSpaceID, SrcPrefix, DstSpaceID, DstAddr, DstPort)` を保持し、再訪を検知した時点で `unreachable (routing_loop_detected)` として打ち切ります。
- **探索リソース上限**: 1 トレースあたりの最大ホップ数（`32`）および最大展開状態数（`1,024`）に上限を設け、超過時は探索を安全に停止します。
- **情報不足の伝播**: 経路上の `SecurityPolicy` に `completeness = 'incomplete'`（ルール未収集）が含まれる場合、他ホップで明示的な `unreachable` が確定しない限り、最終判定を `indeterminate` とします。
