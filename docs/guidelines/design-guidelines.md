# 設計ガイドライン

基本設計原則（SOLID・DRY・YAGNI・KISS）は `docs/guidelines/guidelines.md` を参照。
このドキュメントはバックエンド・フロントエンド固有の設計指針を定義する。

## バックエンド設計

### レイヤー設計

- 責務ごとにレイヤーを分割する（例: Controller / Service / Repository）
- 上位レイヤーは下位レイヤーの抽象（インターフェース）に依存し、具体実装に依存しない
- レイヤーを越えるデータはDTOで明示的に変換する

### API設計

- エンドポイントはリソースを表す名詞を使う（例: `/users`, `/orders`）
- 成功・エラーのレスポンス形式をプロジェクト全体で統一する
- 入力バリデーションはAPIの境界で行う

### APIエラー定義

エラーレスポンスの構造・フィールド定義・セキュリティ制約は [ADR-013](../adr/ADR-013-api-error-structure.md) を参照。以下はその実装指針。

#### HTTPステータスコードとエラーコードの対応

| HTTPステータス | エラーコード | 用途 |
|---|---|---|
| 400 Bad Request | `VALIDATION_ERROR` | リクエストパラメータのバリデーション失敗 |
| 400 Bad Request | `INVALID_REQUEST` | 構造的に不正なリクエスト（JSON parse失敗等） |
| 401 Unauthorized | `UNAUTHORIZED` | 認証情報なし・無効 |
| 403 Forbidden | `FORBIDDEN` | 認証済みだがリソースへのアクセス権限なし |
| 404 Not Found | `NOT_FOUND` | リソースが存在しない |
| 409 Conflict | `CONFLICT` | 一意制約違反など競合状態 |
| 410 Gone | `GONE` | 期限切れなど、以前は存在したが現在はアクセスできないリソース |
| 413 Content Too Large | `PAYLOAD_TOO_LARGE` | リクエストボディが上限を超えた（[ADR-054](../adr/ADR-054-request-body-size-limit.md)） |
| 500 Internal Server Error | `INTERNAL_ERROR` | サーバー内部エラー（詳細はログに記録） |

この表には、複数のAPIで共通に使うエラーコードだけを載せる。共通のエラーコードを新しく追加した場合はこの表を更新する。

同じHTTPステータスのエラーをフロントエンドが理由ごとに処理し分ける場合は、理由を表すAPI固有のエラーコード（例: `TAG_NAME_TAKEN`）を使う。API固有のエラーコードはこの表に追加せず、仕様書のエラー表と、そのAPI専用のエラーレスポンススキーマ（例: `TagConflictErrorResponse`）で定義する。

#### エラーコードの命名規則

- 大文字スネークケースで定義する（例: `NOT_FOUND`, `INVALID_EMAIL_FORMAT`）
- トップレベルのコードはエラー種別を表す（例: `VALIDATION_ERROR`, `UNAUTHORIZED`）
- `details[].code` はフィールドの制約違反を表す（例: `TOO_SHORT`, `REQUIRED`, `INVALID_FORMAT`）

#### 新しいエラーを追加するとき

1. HTTPステータスコードとエラーコードの対応を ADR-013 の対応表に照らして決める
2. 対応するエラーコード定数をバックエンドに定義する
3. `message` はバックエンドで事前定義した英語の文言を使う（ライブラリの生エラーをそのまま渡さない）

```go
// OK: 定義済みの定数と文言を使う
const (
    ErrCodeNotFound        = "NOT_FOUND"
    ErrCodeValidation      = "VALIDATION_ERROR"
    ErrCodeInternal        = "INTERNAL_ERROR"
)

writeError(w, http.StatusNotFound, ErrCodeNotFound, "Resource not found")

// NG: 内部エラーをそのまま渡す
writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
```

#### セキュリティ制約

レスポンスに出してよい情報は [情報取り扱いガイドライン](data-handling-guidelines.md) に従う。

`500 Internal Server Error` の `message` は常に `"Internal server error"` 固定とし、詳細はログにのみ記録する。

### ログ・メトリクス・トレーシング

ログレベルの使い分け・構造化フィールドのルール・エラーログの出し方・メトリクス命名規則・トレーシングのスパン粒度は [オブザーバビリティガイドライン](observability-guidelines.md) を参照。

### ドメイン設計

- ドメイン固有の用語はコード・ドキュメント全体で統一する（`docs/domain/` 参照）
- ビジネスルールはドメイン層に集約し、インフラ層に漏らさない

#### ドメインサービス

複数のUseCaseで共有するドメイン操作のうち、Repositoryからの読み込み、または複数の集約の組み合わせが必要なものはドメインサービスにする。Repositoryを使わない1集約内のロジックは、その集約のパッケージ（`domain/<集約>/`）に置く。

- 置き場所: `apps/backend/domain/service/<名前>/` に構造体と `New...` コンストラクタを置き、`infrastructure/di/container.go` に登録する。UseCaseは構造体をコンストラクタ引数で受け取る
- Repositoryは参照系（`Find*`・`*ForUpdate`・`Count*`）だけを呼ぶ。保存・更新・削除はドメインサービスでは行わず、判断の結果（更新後の集約、削除するかどうか等）を返す。UseCaseがその結果に従って `Create*` / `Update*` / `Delete*` を呼ぶ
- Repositoryは `repo` または `〜Repo` という名前のフィールドに持つ。golangci-lintのforbidigoがこの名前で書き込みメソッドの呼び出しを検出する
- テスト: ドメインサービスごとに単体テストを書く。UseCaseのテストでは、mockのRepositoryから実際のドメインサービスを組み立てて渡す

## フロントエンド設計

### UIコンポーネント設計

- コンポーネントの責務を1つに絞る
- Presentational（表示のみ）と Container（ロジック・状態管理）を分離する
- 再利用するコンポーネントはProps/Stateのインターフェースを先に設計する

### 状態管理設計

- グローバル状態: 複数コンポーネント間で共有するデータのみ
- ローカル状態: そのコンポーネントで完結するデータ
- 状態の更新フローを一方向に保つ（単方向データフロー）
- 他の状態やサーバー状態（クエリのデータ）から導ける値は、状態として持たずに描画時に導出する。`useEffect` で監視して別の状態へ書き戻すと、書き戻すまでの描画で古い値が使われ、取得途中のデータで状態が上書きされる

### 画面遷移設計

- 画面一覧とルーティングを定義する
- 認証が必要な画面と不要な画面を明示する
- 遷移条件（成功時・エラー時・未ログイン時）を定義する

### API通信設計

- 呼び出すAPIのエンドポイント・リクエスト・レスポンス形式を設計ドキュメントに明示する
- ローディング状態・エラー状態のハンドリング方針を定める
- エラーレスポンスの扱いを統一する（グローバルハンドリング vs 個別ハンドリング）
