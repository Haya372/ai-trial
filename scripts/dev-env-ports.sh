#!/bin/bash
# mise.toml の [env] の _.source から読み込み、このworktreeのポートを環境変数にする（ADR-049）。
# mise経由のコマンド（マイグレーション・E2Eテストなど）を実行するたびに読み込まれるため、
# 番号がまだないworktreeでも、既定のポート（メインのworktreeのDB・Redisなど）に接続する前に番号を割り当てる。
# gitリポジトリの外（ソースを展開しただけの環境など）では何もせず、mise.toml の既定値を使う。

if _dev_env_root=$(git rev-parse --show-toplevel 2> /dev/null); then
  _dev_env_script="$(dirname "${BASH_SOURCE[0]}")/dev-env.sh"
  # mise は _.source が失敗しても既定のポートで続け、メインのworktreeのDBなどに接続してしまう。
  # 割り当てに失敗したら、ポートを無効な値にして、接続する前にエラーで止まるようにする
  if ! bash "$_dev_env_script" ports > /dev/null; then
    while IFS= read -r _dev_env_name; do
      export "$_dev_env_name=unassigned"
    done < <(bash "$_dev_env_script" names)
    unset _dev_env_root _dev_env_script _dev_env_name
    return 1
  fi
  unset _dev_env_script
  # ports.env はシェルとして実行せず、「名前=値」の行だけを読む
  while IFS='=' read -r _dev_env_name _dev_env_value; do
    if [[ "$_dev_env_name" =~ ^[A-Z_][A-Z0-9_]*$ ]]; then
      export "$_dev_env_name=$_dev_env_value"
    fi
  done < "$_dev_env_root/.dev-env/ports.env"
  unset _dev_env_name _dev_env_value
fi
unset _dev_env_root
