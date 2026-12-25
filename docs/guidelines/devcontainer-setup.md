# Dev Container セットアップガイド

## 概要

このプロジェクトはDev Containerを使った開発環境の隔離をサポートしています。
ホストマシンへのツールインストール不要で開発できます。

## 前提条件

- [Docker Desktop](https://www.docker.com/products/docker-desktop/) または Docker Engine
- [VS Code](https://code.visualstudio.com/) + [Dev Containers 拡張機能](https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.remote-containers)

## セットアップ手順

### 1. コンテナを起動する

VS Code でリポジトリを開き、コマンドパレット（`Cmd+Shift+P`）から以下を実行します：

```text
Dev Containers: Reopen in Container
```

初回起動時は以下が自動実行されます：

- Docker イメージのビルド（Ubuntu 24.04 + mise）
- PostgreSQL コンテナの起動
- `mise install` による全ツールのインストール
- `pnpm install` による Node.js 依存関係のインストール

### 2. 動作確認

コンテナ内で以下を実行してツールが正常にインストールされているか確認します：

```bash
# ツールバージョン確認
mise list

# Go ビルド確認
cd apps/backend && go build ./...

# フロントエンドビルド確認
mise exec -- pnpm build
```

## 開発中のコマンド実行

CLAUDE.md に記載の通り、pnpm コマンドは `mise exec -- pnpm <command>` で実行します。

```bash
# バックエンド起動
cd apps/backend && go run ./cmd/server

# フロントエンド起動
mise exec -- pnpm dev:web
```

## ポートフォワード

| ポート | 用途 |
|--------|------|
| 8080   | Backend API |
| 5173   | Frontend (Vite) |
| 5432   | PostgreSQL |

## Claude Code のサンドボックス設定

`.claude/settings.json` でサンドボックスが設定されています。
Dev Container 内では `bubblewrap` によるファイルシステム・ネットワーク分離が有効になります。

| 設定 | 値 | 説明 |
|---|---|---|
| `sandbox.enabled` | `true` | サンドボックス有効 |
| `sandbox.autoAllowBashIfSandboxed` | `true` | サンドボックス内で実行されるBashコマンドは許可プロンプトを省略 |
| `sandbox.allowUnsandboxedCommands` | `false` | `dangerouslyDisableSandbox` によるサンドボックス回避を禁止し、全コマンドをサンドボックス経由に強制 |
| `sandbox.enableWeakerNetworkIsolation` | `true` | TLS証明書検証などで`trustd`へのアクセスが必要なツール（gh/gcloud等）のために分離を緩和 |
| `sandbox.excludedCommands` | `docker *`・`gh stack *`・`git push/fetch/pull/ls-remote *`・`go test*`・`make test-coverage TAGS=integration`・`bash scripts/dev-env.sh *` | サンドボックスの外で実行するコマンド。docker・`go test*`・統合テスト（Testcontainers）・`dev-env.sh` は Docker のソケットに、git の push・fetch 系と `gh stack` は `~/.ssh` を使う SSH に接続するため |
| `sandbox.credentials.files` | `~/.aws`, `~/.ssh` | クレデンシャルファイルを読み取り禁止 |
| `sandbox.network.allowedDomains` | GitHub, npm, Go など | Bash コマンドが到達できるドメイン |
| `sandbox.filesystem.allowRead` | `["./.env.example"]` | `.env.*` の読み取り拒否のうち、mise が環境変数解決に使う `.env.example` のみ許可 |
| `permissions.disableBypassPermissionsMode` | `"disable"` | Bypass Permissions モードへの切り替えを禁止 |

`hooks.PreToolUse`（matcher: `Bash`）には、`git commit -m "$(cat <<EOF ... EOF)"` のようなheredoc×コマンド置換パターンを検知してブロックするhook（`.claude/hooks/sandbox-command-guard.sh`）を設定しています。このパターンはサンドボックス環境によって不安定になることがあるため、`$TMPDIR` 配下に一時ファイルを書いて `git commit -F <file>` / `gh pr create --body-file <file>` を使う方式に誘導します。

同じhookで、`git push` / `git fetch` / `git pull` / `git ls-remote` / `gh stack` をパイプ・`&&`・`;`・改行で他のコマンドと連結することもブロックします。`sandbox.excludedCommands` はコマンド単独で実行したときだけ効き、連結するとコマンド全体がサンドボックス内で実行されて `~/.ssh` を読めずに失敗するためです。

### `excludedCommands` と `permissions.allow`

- `sandbox.excludedCommands`: サンドボックスの外で実行するかを決める。外で動くコマンドは `autoAllowBashIfSandboxed` の対象にならず、`permissions.allow` に一致しなければ実行前にプロンプトが出る
- `permissions.allow`: プロンプトなしで実行するかを決める

`excludedCommands` のコマンドはサンドボックスのファイル制限（`~/.ssh` の読み取り拒否・書き込み範囲）を受けないため、`excludedCommands` と `permissions.allow` の両方に入れるのは、制限を迂回できない操作だけにする。

| コマンド | 方針 |
|---|---|
| `git` | 認証・TLSを使う `push`・`fetch`・`pull`・`ls-remote` だけをサンドボックスの外で実行する。`commit`・`checkout`・`log --output` 等はサンドボックス内で動き、書き込み範囲の外には書けない |
| `docker` | ソケットに接続するためサンドボックスの外で実行する。自動許可は読み取りだけのサブコマンド（`docker ps`・`docker logs`・`docker compose ps`・`docker compose logs`）に限る。`docker run`・`docker compose run/exec/up` はホストのディレクトリをマウントできるため、プロンプトで確認する。環境の起動・停止は `bash scripts/dev-env.sh` を使う |
| `gh` | サンドボックス内で実行する（`enableWeakerNetworkIsolation` で認証・TLSが通る）。内部で git の push・fetch を使う `gh stack` だけをサンドボックスの外で実行し、プロンプトで確認する。`gh pr checkout` などの git を使うサブコマンドがサンドボックス内で失敗した場合は、ユーザーにプロンプトで `!` を付けて実行するよう依頼する |

`git push`・`git pull` はサンドボックスの外で lefthook の hook を実行し、hook が呼ぶ `lefthook.yml`・`scripts/` はサンドボックス内から書き換えられる。プロンプトには実行される hook の内容が表示されず、確認しても書き換えに気付けないため、自動許可を続ける（#278 と同じ種類の経路）。

作業ツリーを書き換える git のコマンド（`checkout`・`switch`・`merge`・`rebase`・`cherry-pick`・`stash pop`・`restore` など）はサンドボックス内で動くため、`.agents/skills`・`.claude/settings.json`・`.claude/hooks` のファイルを書き換えるときは `Operation not permitted` で失敗する。この場合は、途中まで進んだ操作を戻してから（`git merge --abort`・`git rebase --abort` など）、ユーザーにプロンプトで `!` を付けて同じコマンドを実行するよう依頼する。

`git commit` もサンドボックス内で動き、lefthook の pre-commit もサンドボックス内で実行される。Go のモジュールキャッシュ（`go env GOMODCACHE`）はサンドボックスの書き込み範囲の外なので、`apps/backend/go.mod` で新しいモジュールを追加・更新したときは、コミットの前にユーザーにプロンプトで `! cd apps/backend && go mod download` を実行するよう依頼する。モジュールキャッシュを `allowWrite` に加えないのは、サンドボックスの外で動く `go test`・pre-push の `go build` が、サンドボックス内で書き換えたモジュールを実行することになるため。

`enableWeakerNestedSandbox: true` は `postCreateCommand` によってコンテナ内の `.claude/settings.local.json` にのみ書き込まれます。ホスト直実行時には適用されません。

コンテナ内で Claude Code を起動することでコンテナとサンドボックスの二重隔離が得られます。

> **注意**: `docker-compose.yml` の `security_opt: apparmor=unconfined` は Ubuntu 24.04 で bubblewrap がユーザー名前空間を作成するために必要な設定です。AppArmor プロファイルを `bwrap` のみに限定して適用しており、コンテナ全体を無制限にするわけではありません。

```bash
# コンテナ内で Claude Code を起動
claude
```

## トラブルシューティング

### PostgreSQL に接続できない

`DB_HOST=postgres` が環境変数に設定されているか確認してください。
`devcontainer.json` の `remoteEnv` で自動設定されています。

### mise のツールが見つからない

```bash
mise install
```

を再実行してください。
