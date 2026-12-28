---
name: implementation
description: TDD（Red-Green-Refactor）で実装するとき。
---

# 実装スキル

## 目的

設計ドキュメントのインターフェースを忠実に実装する。
Red-Green-Refactorサイクル自体は一般的なTDDの進め方に従う（Claude Codeでは `superpowers:test-driven-development` スキルを使う）。
このスキルはそれに加えて、このリポジトリ固有の前提・ルールを定義する。

---

## 前提

このスキルは以下が揃っていることを前提とする。まだ揃っていない場合は先に対応すること。

| 前提 | 確認方法 |
|---|---|
| 詳細設計ドキュメントが存在する | `docs/` 配下の設計ドキュメントを確認 |
| テストコードが先に書かれている（Red状態） | テストを実行し、意図した理由で失敗していることを確認 |

テストコードがまだない場合は、先に **test-design スキル** を使ってテストを書く。

---

## 手順

1. 詳細設計ドキュメントを読み、実装するインターフェース（関数シグネチャ・型・責務）を把握する。バグ修正では、最初のテストを書く前に `verify-behavior` スキルで、Issueの再現手順を修正前のコードで実行し、修正前の結果を記録する
2. Red-Green-Refactorサイクルに従って実装する（Claude Codeでは `superpowers:test-driven-development` スキルに従う）
   - 設計ドキュメントのインターフェースを厳守する
   - コミットする前に、追加・変更したコードコメント・抑止コメントの理由に書いた根拠（「仕様で決まっている」「この呼び出しでは〜になる」など）を、参照先のコード・仕様書を読み直して確かめる（Claude Codeでは `pr-review-toolkit:comment-analyzer` に差分のコメントを確認させる）
   - 1サイクルを小さく保ち、完了したらコミットする（コミットメッセージは `commit` スキルの規約に沿う）
3. 次のテストケースを選び、1に戻る
4. すべてのテストケースを実装したら、`verify-behavior` スキルで、実装した振る舞いを実際に動かして確かめ、確認結果を記録する
5. ユーザーに確認せず `docs/guidelines/development-flow.md` の「7. PRレビュー」の手順を続けて実行する

---

## チェックリスト

実装完了前に以下を確認する。

- [ ] すべてのテストが意図した理由で一度失敗（Red）し、現在はパス（Green）しているか（Claude Codeでは `superpowers:test-driven-development` の Verification Checklist も満たす）
- [ ] 設計ドキュメントのインターフェースと実装が一致しているか
- [ ] コミットメッセージは `commit` スキルの規約に沿っているか
- [ ] 追加・変更したコードコメントが `docs/guidelines/guidelines.md` の「コードコメント」に沿っているか
- [ ] 途中で方針を変えた場合は、変更前の方針のまま残ったコードコメントがないか（Claude Codeでは `pr-review-toolkit:comment-analyzer` に差分のコメントを確認させる）
- [ ] 各アサーションが単独で失敗しうるかを、実装や定数を一時的に壊して確かめたか（`docs/guidelines/test-guidelines.md` の「失敗しうるアサーション」）
- [ ] `verify-behavior` スキルで、受け入れ条件ごとの振る舞いを確かめ、確認結果を記録したか

---

## HTTPハンドラーを実装するとき・エンドポイントの振る舞いを変えるとき

HTTPハンドラーを実装したとき、またはどの層の変更であってもエンドポイントのレスポンスやDBに書き込む内容が変わるときは、ユニットテストに加え、**ルート統合テスト**も追加・更新する。
ルート統合テストも実装より先に書き、変更前のコードで失敗することを確認する。

統合テストはtestcontainersでDBを起動して実際のHTTPリクエスト/レスポンスを検証する。ファイルの置き場所とテスト関数名は `docs/guidelines/test-guidelines.md` の「ルート統合テストのファイル配置」に従う。

既存エンドポイントの振る舞いを変えたときは、変わったレスポンス・DBに書き込む内容を確かめるケースを書く。

新しいHTTPハンドラーで最低限カバーすべきケース:

- 未認証時の 401 返却
- 正常系: 期待するレスポンス構造と値
- ユーザー分離: 他ユーザーのデータが混入しないこと

---

## フロントエンドのUI変更を実装するとき

画面の見た目や挙動に関わる変更を行った場合、テストのパス確認だけでなく、Playwright MCPを使って実際にブラウザ上で動作確認する。

1. `bash scripts/dev-env.sh up` を単独で実行し、自分のworktreeの環境一式を起動する。起動済みでGoのコードを変えた場合は `bash scripts/dev-env.sh restart-backend` を実行する
2. Playwright MCPの `browser_navigate` で、`bash scripts/dev-env.sh up` が出力した `http://localhost:<WEB_PORT>` の対象ページに遷移し、`browser_snapshot` 等で意図通り表示・動作しているか確認する
3. 確認が終わったら `bash scripts/dev-env.sh down` で停止する

`make dev/*` ではなくスクリプトを直接実行する理由と、複数のworktreeで並列に確認するときの注意は、`docs/guidelines/playwright-mcp-guide.md` を参照。

---

## よくある落とし穴

| 落とし穴 | 対処 |
|---|---|
| エンドポイントのレスポンスやDBに書き込む内容が変わる変更を、ユニットテストだけで終わらせる | 統合テストも実装する（上記「HTTPハンドラーを実装するとき・エンドポイントの振る舞いを変えるとき」参照） |
| 新規依存パッケージをキャレット等のレンジ指定で追加する | 追加先の `package.json` 内の既存の依存関係のバージョン指定方式（完全固定 or レンジ）に合わせる |
| READMEやコメントに「見ればわかること」を書く | コードコメントだけでなく、実装に伴い作成・更新するドキュメントにも `docs/guidelines/document-review-criteria.md` の観点を適用する |
| テーブル・カラムを変更したとき、旧カラムを使う箇所の洗い出しをリポジトリの利用箇所だけで済ませる | テーブル名・カラム名で全文検索する。統合テスト内の生SQLも対象に含める。`go vet -tags=integration` は SQL 文字列を検査しないため、コンパイルが通っても不整合は検出できない |
| Docker が使えない環境で、統合テストを実行できないまま「完了」とする | ユーザーに確認せず「7. PRレビュー」の手順へ進み、ローカルで実行できず変更前のコードで失敗すること（Red）を確認できていないことをPR本文に書く。テストが通ることは CI の結果で確認する。未実行のテストを「通った」と扱わない |
| コードコメントを、処理の説明・テストで確かめている内容・レビュー対応の経緯・仕様書やIssueの番号まで書く | `docs/guidelines/guidelines.md` の「コードコメント」に沿い、コードから読み取れない理由があるときだけ書く |
| `mise exec -- pnpm generate` の出力を捨て、失敗を無視して進める | 出力を表示して実行し、終了コードが0以外なら原因を確かめて解消してから進める。テストのコンパイルが通っても、古い生成コードのまま進んでいる可能性がある |
| 変換・検証・探索などの処理を、既存の同じ処理を探さずに新しく書く | 書く前に、同じ型・同じエラー・同じ判定を扱う既存の関数を `git grep` で探し、あれば呼び出すか共通化する |
| `go:embed` で読み込むテキストファイルを、`.gitattributes` で改行コードを固定していないディレクトリに追加する | `.gitattributes` にそのディレクトリの `text eol=lf` を追加する。Windowsの `core.autocrlf=true` でCRLFになり、埋め込んだ内容が変わる |
| Red を確認するために本番コードを一時的に改変し、`cp`/`mv` で戻す | `cp`/`mv` は上書き確認で止まり、改変したままハングしうる。Edit ツールで元の行に戻し、戻したことを確認する |

---

## 参照ドキュメント

- `superpowers:test-driven-development` — Red-Green-Refactorサイクルの詳細（Claude Codeのみ）
- `docs/guidelines/guidelines.md` — 設計原則
- `docs/guidelines/document-review-criteria.md` — ドキュメント作成時の観点（正確性・完全性・明瞭さ等）
- `docs/guidelines/development-flow.md` — 全体の開発フロー（PRD → Issue → 詳細設計 → TDD実装 → PRレビュー → マージ）
- `docs/guidelines/transaction-guidelines.md` — トランザクション管理（DBへの書き込みを伴うCommandを実装するとき）
- `docs/guidelines/playwright-mcp-guide.md` — Playwright MCPによるUI動作確認（フロントエンドのUI変更を実装するとき）
