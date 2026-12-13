# 03. 可視化 UI・5 ビュー投影・GUI 編集設計書

本ドキュメントでは、Astrolis フロントエンド（React + TypeScript + React Flow + ELK.js）における 5 つの可視化ビューのグラフ投影仕様、YAML 入出力と GUI 編集の統合方式、およびフロントエンドのセキュリティ仕様を定義します。

---

## 1. UI 構造：Explorer Canvas

Astrolis はインタラクティブなネットワーク構成図（**Explorer Canvas**）を主画面とし、以下の操作を提供します。

- **階層複合ノードとドリルダウン**: `CloudAccount` → 親 `Network` (VPC/VNet) → 子 `Network` (Subnet) を React Flow の入れ子ノード（Subflows）として描画し、ズームおよび折りたたみ（Collapse / Expand）によって表示粒度を制御します。
- **空間横断 IP / CIDR 検索**: 指定された IP アドレスや CIDR に対し、一致する全 `AddressSpace` の Prefix / Subnet ノードと、**NAT 変換後の別名アドレスが通過する Attachment / Gateway** を同時にハイライトします。
- **インスペクタ（詳細・編集ドロワー）**: 選択中のノード・エッジについて、変換前後の CIDR 対応表、適用 Route Table、BGP 広告 Prefix の参照および属性編集フォームを表示します。

---

## 2. 5 つの可視化ビューとグラフ投影仕様

バックエンド（`internal/topology`）は、正規化された正本テーブル群から各ビュー種別（`view_kind`）に応じた `GraphViewResponse`（ノード配列・エッジ配列・メタデータ）を投影生成します。

| ビュー種別 (`view_kind`) | 投影されるノード（Nodes） | 投影されるエッジ（Edges） | 視覚表現・バッジ |
| :--- | :--- | :--- | :--- |
| **`overview`**（全体 NW） | `CloudAccount`（拠点・クラウド単位集約）、境界 `NetworkFunction`（DX/ER/VPN GW） | 拠点・クラウド間を跨ぐ `Connection`（専用線・VPN） | 回線種別（専用線＝太実線、VPN＝二重線）、BGP 有無、稼働ステータス |
| **`logical`**（論理トポロジー） | `CloudAccount` ⊃ `Network` (VPC/VNet ⊃ Subnet)、`NetworkFunction` (TGW/Hub/NAT/FW/Endpoint)、`Attachment` | `Network` ↔ `Attachment` ↔ `NetworkFunction`、および `Connection` (Peering/VPN) | AddressSpace 色分け枠、NAT バッジ（`SNAT`/`DNAT`/`2xNAT`）、重複 CIDR 警告アイコン |
| **`ipam`**（アドレス空間） | `AddressSpace` コンテナ ⊃ `Prefix` 階層ツリー（`parent_id` 構造） | 包含階層エッジ、**空間間の重複 CIDR 警告エッジ（赤破線）**、**Static Prefix NAT 写像エッジ（青破線）** | CIDR 利用率バー、Role（`vpc_block`, `subnet`, `nat_pool`）、重複衝突ハイライト |
| **`routing`**（ルーティング） | `RoutingDomain` ⊃ `RouteTable`、`Attachment`、`Network` | Association（実線：参照 RT）、Propagation（点線矢印：経路伝播）、`RouteAdvertisement`（BGP 広告エッジ） | 広告前 CIDR → 広告後 CIDR ラベル（例：`10.0.0.0/16 ↦ 172.20.0.0/16`）、経路分離境界 |
| **`trace`**（通信経路） | 経路上の `Network`、`Attachment`、`NetworkFunction`（非該当ノードは減光表示） | ホップ遷移エッジ（ECMP や動的 NAT 候補の分岐を含む） | 各ホップの `PacketState` カード（変換前後の `Src IP:Port → Dst IP:Port`）、3値判定ステータス |

### 接続状態と到達性の視覚的表現

- **リンクあり ＋ 経路開通**: 実線エッジで描画します。
- **リンクあり ＋ 経路分離（例：同一 TGW 上の別 Route Table 分離）**: グレーアウト＋遮断マーカー（`⊘ No Route`）を表示し、論理的隔離状態を明示します。
- **情報不足による判定不能**: アンバー色の破線＋`? Indeterminate` バッジを表示します。

---

## 3. GUI 編集・YAML 入出力・自動レイアウトの統合仕様

宣言的 YAML のインポート／エクスポートと React Flow 上での GUI 直接編集を両立するため、**ドメイン正本データとレイアウト座標データを分離**します。

```mermaid
flowchart LR
    YAML["YAML ファイル (topology.yaml)"]
    GUI["React Flow GUI エディタ"]
    API["Astrolis REST API"]
    Canon[("正本テーブル群 (working snapshot)")]
    Layout[("diagram_layouts テーブル (座標・折りたたみ状態)")]
    ELK["ELK.js 自動レイアウトエンジン"]

    YAML -->|"POST /import (logical_key 突合)"| API
    GUI -->|"POST/PATCH/DELETE リソース編集"| API
    GUI -->|"PUT /views/{kind}/layout (座標保存)"| API
    API --> Canon
    API --> Layout
    Canon -->|"GET /views/{kind}"| ELK
    Layout -->|"保存済みピン留め座標を優先マージ"| ELK
    ELK -->|"描画"| GUI
    Canon -->|"GET /export"| YAML
```

1. **正本データの一元管理**:
   - YAML インポートおよび GUI 編集はいずれも `working` スナップショットの正規化テーブル群を更新します。
   - GUI での新規リソース作成時も `logical_key`（例：`vpc-shared-01`）を付与し、`GET .../export` 実行時に決定的な構造の YAML を出力します。
2. **ELK.js 自動レイアウトと手動配置のマージ**:
   - `diagram_layouts` に座標が未保存のノードは **ELK.js（`layered` アルゴリズム、複合ノード階層対応）** によって自動配置します。
   - ユーザーが手動で移動・保存したノード座標は `diagram_layouts.node_positions`（`logical_key` キー）に保持し、再インポート後も配置を維持します。
3. **GUI 編集機能仕様**:
   - キャンバスおよびインスペクタからの `AddressSpace` / `Prefix` / `Network` / `NetworkFunction` / `Attachment` / `Connection` / `RouteTable` / `NatPolicy` の追加・更新・削除。
   - ノード間ハンドル接続による `Attachment` および `Connection` の作成モーダル起動。
   - `working` スナップショットからの不変 `design` スナップショット作成、および YAML インポート／エクスポート。

---

## 4. フロントエンド・セキュリティ仕様

### 4.1 XSS 防止と DOM レンダリング

- **フレームワーク標準エスケープの強制**:
  - DB・YAML・外部 API 由来のあらゆる文字列を信頼できない入力として扱い、React JSX の標準バインディング（`{node.name}` 等）とクォート済み属性のみで描画します。
- **危険な DOM API の禁止**:
  - `dangerouslySetInnerHTML` の使用を禁止します（リッチテキスト描画が不可欠な要件が発生した場合は `DOMPurify.sanitize()` を強制適用）。
  - Vanilla DOM 操作における `innerHTML`, `outerHTML`, `document.write`, `insertAdjacentHTML` を禁止し、要素消去には `element.replaceChildren()`、テキスト設定には `textContent`、静的 SVG 等の生成には JSX または `document.createElementNS()` / `DOMParser` を使用します。

### 4.2 セッション・ストレージ管理

- **ブラウザストレージへの機密保存禁止**:
  - 認証トークン、Session ID、API キーを `localStorage` / `sessionStorage` に保存しません。
  - API 通信は HTTPS 上の `__Host-` プレフィックス付き `HttpOnly; Secure; SameSite=Lax` Cookie と `X-CSRF-Token` ヘッダによって行います。
- **ログアウト時の状態消去**:
  - ログアウト時はサーバ側セッション無効化 API 呼び出し後にクライアント側の全メモリキャッシュを破棄し、`window.location.assign('/login')` によるフルリロードを実行します。

### 4.3 PII マスキング・ログ出力・UI ダイアログ

- **PII マスキング**:
  - メンバー一覧や監査ログ表示において、メールアドレス等の個人識別情報は UI ラベル上でマスキング（例：`t***@example.com`）して表示します。
- **ログとダイアログ規約**:
  - `console.log` / `console.warn` 等へのユーザー構造体、トークン、内部スタックトレースの出力を禁止します。
  - ブラウザネイティブの `alert()`, `confirm()`, `prompt()` を禁止し、すべての確認・通知 UI に React モーダル／トーストコンポーネントを使用します。
