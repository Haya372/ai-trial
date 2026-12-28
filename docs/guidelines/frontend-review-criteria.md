# フロントエンド レビュー観点

## ガイドライン準拠

以下のガイドラインに沿っているか確認する。

- `docs/guidelines/guidelines.md` — 設計原則（SOLID・DRY・YAGNI・KISS・コメント）
- `docs/guidelines/design-guidelines.md` — フロントエンド設計（コンポーネント・状態管理・API通信設計）
- `docs/guidelines/component-guidelines.md` — UIコンポーネント実装（variant・className・cva）

## レビュー固有の観点

ガイドラインに定義されていないが、PRで確認が必要な観点。

### セキュリティ

- `dangerouslySetInnerHTML`・`ref` 経由の `innerHTML`・`insertAdjacentHTML` など、HTMLを直接描画する箇所に渡すユーザー入力・APIレスポンス由来の文字列を、DOMPurifyなどのサニタイズライブラリに通しているか（手書きの置換・正規表現でのタグ除去はサニタイズとみなさない）
- ユーザー入力を含むURLを `href`・`src` に設定する箇所で、`new URL(v, location.origin)` で解析した `protocol` が `http:`・`https:` であることを確認しているか
- `eval`・`new Function`・文字列を渡す `setTimeout` に、ユーザー入力・APIレスポンス由来の文字列を渡していないか
- 遷移先（`navigate`・`redirect`・`window.location`）にクエリパラメータなどのユーザー入力を使う箇所で、`new URL(v, location.origin).origin === location.origin` を確認し、同一オリジンへの遷移だけを許可しているか（ログイン後に元のページへ戻す処理など）。文字列の先頭だけを見る判定は、ブラウザが解析前にタブ・改行を除去するため回避される
- 認証トークン・機密情報を `localStorage`・`sessionStorage`・JavaScriptから読めるCookieに保存していないか
- 機密情報（APIキー・シークレット）がクライアントのコードや、ビルド時にバンドルされる環境変数（`VITE_` で始まるもの）に含まれていないか
- URLに認証情報（共有トークンなど）を含むルートがあるアプリで、すべてのルートに返す `index.html` に `Referrer-Policy: no-referrer` を設定しているか。設定はレスポンスヘッダー、または `<head>` 内でリクエストを発生させる要素（`link`・`script` など）より前に置いた静的な `<meta name="referrer" content="no-referrer">` で行う（SPAは全ルートで1つのドキュメントを共有するため、トークンを含むルートだけにヘッダーを返しても、別のルートから遷移した場合は効かない。metaは解析された後のリクエストにだけ効くため、Reactから実行時に挿入したり、`link` の後に置いたりすると、それより前のリクエストでRefererが送られる）
- URLに認証情報を含むルートがあるアプリで、どのルートでも、ページのURLを外部に送信するコード（外部ドメインのスクリプト、npmで入れた解析・エラー追跡のSDKなど）を読み込んでいないか。読み込む場合は、送信前にURLからトークンを除去しているか（SPAは全ルートで1つのドキュメントを共有するため、別のルートで読み込んだコードも遷移後に `location.href` からトークンを読める。SRIを付けても防げない）
- 外部ドメインのスクリプト・スタイルシートを読み込む場合、npmパッケージとしてバンドルするか、`integrity` 属性（SRI）を付けているか
- `postMessage` の受信側で `event.origin` を確認し、送信側で `targetOrigin` に `'*'` ではなく送信先のオリジンを指定しているか
- 権限によって操作を制限する箇所で、ボタンの非表示・無効化だけで制限せず、対応するAPIでも認可しているか
- Semgrepの抑止コメント（`// nosemgrep: <rule-id>`）が対象のルールIDを指定し、指摘を修正せずに抑止してよい理由（誤検知である根拠など）を同じ行か直前の行に書いているか
- `.oxlintrc.jsonc` の `overrides` で除外したルールが、コードを直して解消できないものに限られ、`files` で対象を絞り、理由のコメントを添えているか
- `.oxlintrc.jsonc` で無効化したルールが、アプリ全体で合わないものに限られ、その理由のコメントを添えているか

### パフォーマンス

- 不必要な再レンダリングが発生していないか（メモ化の欠如・依存配列の誤り）
- `useEffect` の依存配列が正確か（不足・過剰どちらも問題）
- 重い処理が `useMemo` / `useCallback` でメモ化されているか

### アクセシビリティ

- インタラクティブ要素（ボタン・リンク）に `aria-label` またはテキストコンテンツがあるか
- フォーム要素に `label` が関連付けられているか
- セマンティックなHTML要素が使われているか（`div` のクリックイベントより `button` を使うべき）
- キーボード操作（Tab・Enter・Escape）が機能するか

### エラー・ローディング処理

- データ取得中のローディング状態が表示されるか
- エラー時のフォールバックUIがあるか
- エラー境界（Error Boundary）が適切に配置されているか
