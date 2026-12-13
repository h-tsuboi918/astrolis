# 01. アーキテクチャ・インフラ・セキュリティ設計書

本ドキュメントでは、Astrolis のアプリケーション構造、デプロイメント構成、およびセキュリティ設計を定義します。

---

## 1. アプリケーションアーキテクチャ：モジュラーモノリス

Astrolis は **「PostgreSQL と単一のコンテナイメージで完結するモジュラーモノリス」** として構成します。

- **パッケージ境界による責務分離**: Go の `internal/` 配下でドメインごとにパッケージを分離し、単一バイナリ内で API 提供・グラフ投影・経路解析・構成収集を実行します。
- **PostgreSQL への状態集約**:
  - 正本データは PostgreSQL の正規化テーブルとネイティブネットワーク型（`cidr` / `inet` / `int4range` / `jsonb`）で永続化し、経路探索およびビュー向けグラフ投影は Go プロセスのインメモリ上で処理します。
  - 非同期収集やインポートのジョブ状態は PostgreSQL の `collection_jobs` テーブルとトランザクションロックで管理します。
- **フロントエンド同梱配布**: React + TypeScript でビルドした静的アセット（`web/dist`）を Go 標準の `embed` パッケージで単一バイナリに内包します。

### 1.1 技術スタック

| レイヤー | 採用技術 | 役割 |
| :--- | :--- | :--- |
| **Backend 言語** | Go (1.24+) | API サーバー、インメモリ経路探索、`net/netip` による IP/CIDR 演算、クラウド収集 CLI |
| **HTTP Router** | `chi` | ルーティング、認証・CSRF・セキュリティヘッダ・レート制限ミドルウェアの適用 |
| **Database** | PostgreSQL (16 / 17+) | `cidr` / `inet` / `int4range` / `jsonb` 型、GiST インデックス（`inet_ops`）、Row Level Security (RLS) |
| **DB アクセス / Migration** | `pgx/v5` + `sqlc` / `goose` | 型安全なパラメータ化 SQL によるデータアクセス、SQL マイグレーション管理 |
| **Frontend** | React + TypeScript + Vite | Web UI コンポーネント、JSX 標準エスケープによる安全な描画 |
| **グラフ可視化・編集** | React Flow (`@xyflow/react`) + ELK.js | 複合ノード階層表示、インタラクティブ編集、階層型自動レイアウト |
| **API / 宣言的スキーマ** | OpenAPI 3.1 / JSON Schema | REST API 契約および宣言的 YAML 入出力フォーマット検証 |

### 1.2 ディレクトリ構成と依存方向ルール

```text
astrolis/
├── cmd/
│   └── astrolis/           # CLI エントリポイント（serve / collect / migrate / import / export）
├── internal/
│   ├── domain/             # クラウド非依存の純粋ドメイン型（AddressSpace, Prefix, Attachment, NatRule 等）
│   ├── ipam/               # CIDR階層管理・重複検知・NAT別名逆引きユースケース
│   ├── topology/           # 5つの可視化ビュー向けグラフ投影・レイアウト合成
│   ├── routing/            # ルートテーブル・BGP経路広告評価
│   ├── nat/                # アドレス空間変換関数（Static/Dynamic/Twice NAT）評価
│   ├── policy/             # FW / SG / NSG ルール評価
│   ├── simulation/         # PacketState 追跡エンジン ＆ プロバイダ別経路選択アダプター
│   ├── snapshot/           # スナップショット管理・YAML入出力・世代間Diff計算
│   ├── collector/          # 外部構成収集アダプター（コア層から分離）
│   │   ├── aws/
│   │   ├── azure/
│   │   ├── gcp/
│   │   ├── nautobot/
│   │   └── netbox/
│   ├── auth/               # Principal抽象化（IAP JWT / OIDC / API Token / Local Dev）＆ RBAC
│   ├── store/
│   │   └── postgres/       # pgx + sqlc 実装、トランザクション・RLSコンテキスト注入
│   └── api/                # chi HTTPハンドラ、セキュリティミドルウェア、OpenAPI整合レイヤー
├── web/                    # React + TypeScript + React Flow フロントエンド
├── migrations/             # goose PostgreSQL DDL
├── schemas/                # YAML/JSON インポート用 JSON Schema
├── api/                    # OpenAPI 3.1 定義
├── examples/               # リファレンストポロジー YAML
└── deploy/                 # Docker Compose / Terraform 定義
```

**依存方向ルール**:
- `internal/domain`, `ipam`, `routing`, `nat`, `policy`, `simulation` は外部クラウド SDK に一切依存しません。
- クラウドおよび外部 IPAM 固有の API 構造は `internal/collector/*` 内で共通ドメインモデル＋検証済み `properties JSONB` へ正規化します。

---

## 2. インフラ・デプロイメント設計

コンテナイメージはクラウド非依存であり、Google Cloud（Cloud Run + Cloud SQL）のほか、Docker Compose、AWS ECS/Fargate、Azure Container Apps 上で同一バイナリとして動作します。

### 2.1 単一コンテナのマルチモード起動

Web サーバーとバッチ処理は同一コンテナイメージのサブコマンドで分離して実行します。

```mermaid
flowchart TB
    AR["Artifact Registry (astrolis:tag)"]
    CRS["Cloud Run Service: astrolis serve"]
    CRJ_Col["Cloud Run Jobs: astrolis collect --provider aws|azure|gcp"]
    CRJ_Mig["Cloud Run Jobs: astrolis migrate"]
    Sched["Cloud Scheduler (定期実行トリガー)"]
    SQL[("Cloud SQL for PostgreSQL")]

    AR --> CRS
    AR --> CRJ_Col
    AR --> CRJ_Mig
    Sched -->|"IAM 認証トリガー"| CRJ_Col
    CRS -->|"Cloud SQL Go Connector + IAM DB Auth"| SQL
    CRJ_Col -->|"Cloud SQL Go Connector + IAM DB Auth"| SQL
    CRJ_Mig -->|"Migration 専用 DB ロール"| SQL
```

### 2.2 Google Cloud ネットワーク接続パターン

1. **パターン A：IAP ＋ Cloud SQL Connector 構成**
   - Cloud Run Service に **IAP（Identity-Aware Proxy）** を直接統合してユーザー認証を行います。
   - Cloud SQL への接続には **Cloud SQL Go Connector ＋ IAM DB 認証** を使用し、DB パスワードを保持せず暗号化接続を強制します（Authorized Networks は開放せず Connector Enforcement を有効化）。
2. **パターン B：Direct VPC Egress 閉域構成**
   - Cloud SQL を Private IP のみで構成し、Cloud Run から **Direct VPC Egress** で接続します。
   - オンプレミス環境の構成収集では、オンプレミス側に `astrolis collect` コンテナを配置し、HTTPS（Collector API Token 認証）経由でスナップショットを登録します。

### 2.3 リソース・コネクションプール設計基準

- **Cloud Run Service**: 1〜2 vCPU、512 MiB〜2 GiB メモリ、`min-instances: 0`（Scale to Zero 対応）、`max-instances: 5`、`concurrency: 20〜40`、Request-based billing。
- **DB コネクションプール**: 1 インスタンスあたりの `pgxpool` 最大接続数を `5〜10` に制限し、スケールアウト・リビジョン切替・Cloud Run Jobs の同時実行数を合算しても PostgreSQL の `max_connections` 上限を超えないよう制御します。

---

## 3. セキュリティアーキテクチャ

### 3.1 認証（Authentication）とシークレット管理

- **全 API のサーバサイド認証**: `/healthz` を除く全エンドポイントでサーバサイド認証を強制します。
- **認証プロバイダモード**:
  1. `iap`: Google Cloud IAP が付与する署名付き JWT（`x-goog-iap-jwt-assertion`）を検証します。プレーンなメールヘッダの信頼は禁止します。
  2. `oidc`: Keycloak・Microsoft Entra ID 等の標準 OIDC トークン検証および OAuth 2.0 Authorization Code Flow (+ PKCE) を用います。
  3. `api_token`: `astrolis collect` や CI 連携用。トークン平文は発行時のみ返却し、DB（`api_tokens`）には暗号学的ハッシュのみを保存します。トークンは `Authorization` ヘッダでのみ受け付け、URL クエリパラメータでの送信を禁止します。
  4. `none`: ローカル開発専用。サーバのバインド先が `127.0.0.1` / `localhost` かつ開発フラグ明示時のみ起動を許可し、`0.0.0.0` バインド時は起動を拒否（Fail Close）します。
- **JWT 検証規約**:
  - `alg: none` を拒否します。
  - 検証アルゴリズム（`ES256` / `RS256` 等）はサーバ設定で固定し、未検証トークンヘッダ由来の指定に従いません。
  - `iss`, `aud`, `exp`, `iat` クレームをすべて検証します。
- **IdP への認証情報委譲**:
  - ローカルパスワード認証は保持せず、認証・MFA・漏洩パスワード対策は外部 IdP（IAP / OIDC）へ一元化します。
  - `TODO(security)`: スタンドアロン環境向けローカル認証機能を追加する場合は、Argon2id + ユーザー別ソルト、12〜128文字以上のパスワードポリシー、漏洩パスワード検知、MFA を必須要件とします。
- **シークレット管理**:
  - 秘密鍵・クライアントシークレット・認証情報のハードコードおよび固定文字列フォールバックを禁止します。
  - 本番環境では Secret Manager / KMS または環境変数からの注入を必須とし、欠落時はエラー終了（Fail Close）します。テスト環境でのみ暗号学的乱数（`crypto/rand`）による一時鍵生成を許容し、インスタンス限定である旨の警告ログを出力します。

### 3.2 セッション管理・Cookie 保護・CSRF 対策

- **ブラウザストレージへのトークン保存禁止**: Session ID や Bearer トークンの `localStorage` / `sessionStorage` 保存を禁止します。
- **Cookie ハードニング**:
  - Cookie 名は `__Host-astrolis_session`（`__Host-` プレフィックス、`Domain` 未指定、`Path=/`）とします。
  - `HttpOnly; Secure; SameSite=Lax` を付与し、アイドルタイムアウトと絶対有効期限を設定します（無期限セッション禁止）。
- **セッション失効**:
  - ログアウト、アカウント無効化/削除、Workspace メンバー除外時にはサーバ側の全アクティブセッションおよび対象 API トークンを即時失効させます。
  - フロントエンドのログアウト時はクライアントメモリ状態を全消去したうえでフルリロード遷移を行います。
- **CSRF 保護**:
  - Cookie 認証利用時は、全状態変更リクエスト（`POST`, `PUT`, `PATCH`, `DELETE`）に対して CSRF トークン（`X-CSRF-Token` ヘッダによる Synchronizer Token または Host-bound Double Submit Cookie）の検証を必須とし、欠落・不一致時は `403 Forbidden` を返します。

### 3.3 認可（Authorization）・テナント分離・レート制限

- **RBAC ロール定義**:
  - `viewer`: Workspace 内の構成・IPAM・経路解析結果の閲覧
  - `editor`: `working` スナップショット編集、設計スナップショット作成、YAML インポート/エクスポート
  - `collector`: 実環境スナップショット（`discovered` / `plan`）およびジョブ結果の登録
  - `admin`: Workspace メンバー管理、API トークン発行・失効、収集ターゲット管理
- **多層テナント境界**:
  - データアクセス層（`internal/store/postgres`）で全クエリ実行前に対象 `workspace_id` のメンバーシップとロールを検証し、さらに PostgreSQL の Row Level Security (`SET LOCAL app.current_workspace_id = ...`) を併用します。
- **レート制限**:
  - 全 API エンドポイントに IP および Principal 単位のレート制限を適用し、超過時は `429 Too Many Requests` と `Retry-After` ヘッダを返します。

### 3.4 入力検証・YAML 取込防御・データベース保護

- **Allow-list 入力検証**:
  - API 入力、YAML/JSON ファイル、外部収集データ、DB 読み出し文字列はすべて信頼できない入力として扱い、JSON Schema / OpenAPI / ドメインバリデータで型・長さ・形式を検証します。
- **YAML / JSON インポート防御**:
  - ペイロードサイズ上限を **5 MiB** に制限します。
  - 受付形式は UTF-8 の YAML / JSON のみとし、YAML エイリアス展開上限を設定して YAML Bomb を防止します。
  - アップロードデータはディスク・Web ルートに保存せずメモリ上で検証後トランザクション格納します。エクスポート応答には `Content-Disposition: attachment` と `X-Content-Type-Options: nosniff` を付与します。
  - CLI でのローカルファイル読込時はパス正規化とディレクトリ境界検証を行い、外部コマンド実行シンクへのユーザ入力渡しを禁止します。
  - `TODO(security)`: 将来バイナリ添付ファイル保管機能を追加する場合は、Web ルート外・非実行ディレクトリへの UUID リネーム保存、マルウェアスキャン API 連携、アクティブコンテンツ除去（CDR）を実装します。
- **DB 最小権限と SQL インジェクション防止**:
  - SQL 文字列連結を禁止し、`sqlc` + `pgx` のパラメータ化クエリのみを使用します。
  - マイグレーション用 DB ロールとアプリ実行用最小権限 DB ロール（CRUD のみ、スーパーユーザ禁止）を分離し、DB 接続には TLS/mTLS または Cloud SQL Connector を必須とします。
  - SQL エラーや内部スタックトレースはクライアントへ返さず、RFC 9457 Problem Details 形式の汎用エラーに変換し、機密情報をマスクした構造化ログのみをサーバ側に記録します。
- **テスト時のバインド規約**:
  - テスト実行時の API サーバーおよびデータベースは必ず `127.0.0.1`（または `localhost`）のみにバインドし、`0.0.0.0` での待受を禁止します。

### 3.5 HTTP セキュリティヘッダと CORS

全レスポンスに以下のセキュリティヘッダを付与します。

- `Content-Security-Policy: default-src 'self'; script-src 'self' 'nonce-<per-request-random>'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'`
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Permissions-Policy: camera=(), microphone=(), geolocation=(), payment=()`
- `Cache-Control: no-store`
- **許可 HTTP メソッド**: `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS` の allow-list（`TRACE` 無効化）。
- **CORS**: 同一オリジン配信を基本とし、クロスオリジン許可が必要な場合も信頼済みオリジンの明示的 allow-list のみ許可（`*` 禁止）。

---

## 4. システム機能保証シナリオ

Astrolis のドメインモデルと解析エンジンは以下のネットワーク構成シナリオを標準でサポートします。

| シナリオ | システム仕様 |
| :--- | :--- |
| **独立ネットワーク間の CIDR 重複** | 異なる `AddressSpace` として同一 `10.0.0.0/16` を共存管理し、空間横断の重複検知を実行する |
| **CIDR 単位の 1:1 Static Prefix NAT** | `preserve_host_bits: true` により、ホストアドレス（例: `10.0.1.25` ↔ `172.16.1.25`）を双方向に算出・追跡する |
| **多対 1 SNAT / Dynamic Pool** | NAT Pool または Masquerade 代表アドレスを変換候補範囲として表現し、実セッション割当と区別する |
| **Twice NAT（双方向変換）** | 同一境界における送信元・宛先双方の空間および CIDR 変換を単一変換ステップとして評価する |
| **多段 NAT 構成** | 拠点 → 中継空間 → クラウド等の複数境界を跨ぐ段階的なアドレス遷移を追跡する |
| **Transit Hub における経路分離** | 同一 TGW / Hub に接続されていても Route Table が分離されていれば「接続あり・到達経路なし」と判定する |
| **BGP 経路広告変換** | 実 CIDR（例: `10.0.0.0/16`）と NAT 越しに相手空間へ広告される CIDR（例: `172.20.0.0/16`）を区別して保持・表示する |
| **設定情報不足時の安全側判定** | ルール未収集（`completeness: incomplete`）の FW 等が経路上に存在する場合、`reachable` と誤判定せず `indeterminate` を返す |
