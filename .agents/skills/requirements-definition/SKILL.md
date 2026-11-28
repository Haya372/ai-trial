---
name: requirements-definition
description: PRD作成・要件定義が必要なとき。
---

# 要件定義スキル

## 目的

ユーザーや関係者との対話を通じて製品要件を明確にし、`docs/prd/template.md` に沿ったPRDとして文書化する。
このスキルはPDM・Persona（ユーザー視点）の役割で使用する（Claude Codeでは `pdm` / `persona` エージェントが担当する）。

開発フロー上の位置づけ：**PRD作成 → Issue作成 → 仕様定義 → sub-issue起票 → 詳細設計 → TDD実装 → PRレビュー → マージ**
このスキルは最初のステップ「PRD作成」をカバーする。

---

## ワークフロー

以下のステップを順番に進める。各ステップで情報が不足していたら、ユーザーに質問して確認してから次に進む。

---

### ステップ1: 問題の定義

まず「何が問題なのか」を明確にする。実装方法やソリューションの話は後回し。

確認すべき内容：

- 誰が困っているか（具体的なユーザー像）
- 現状ではどうなっているか
- それによってどんな不利益・損失が生じているか
- なぜ今このタイミングで解決する必要があるか

> なぜこのステップが重要か：問題が曖昧なまま進むと、解決策が的外れになる。ユーザーが「機能が欲しい」と言っても、その背景にある問題を掘り下げることで、より本質的な要件にたどり着ける。

---

### ステップ2: ゴールと非ゴールの設定

このPRDで達成する状態（目標）と、扱わない範囲（非目標）をユーザーと決める。

---

### ステップ3: ユーザーストーリーの作成

エンドユーザーの視点から、ユーザーストーリーと受け入れ条件を洗い出す。Persona（ユーザー視点）の観点がこのステップで特に重要になる。

---

### ステップ4: 要件の整理

ユーザーストーリーをもとに、機能要件・非機能要件・制約を整理する。

---

### ステップ5: 成功指標の定義

PRDが達成されたと判断する指標と、その測り方をユーザーと決める。

---

## PRDの文書化

ステップが完了したら、`docs/prd/template.md` に沿い、`write-document` スキルに従ってPRDを作成する。
各セクションの書き方は `docs/guidelines/prd-spec-writing-guidelines.md` の「PRD」に従う。

保存先: `docs/prd/<feature-name>.md`

---

## チェックリスト

- [ ] `docs/guidelines/prd-spec-review-criteria.md` の「PRD」の観点をすべて満たしているか

---

## 次のステップ

PRDが完成したら：

1. PRとしてmainブランチにマージする
2. マージしたPRDをもとに実装IssueをGitHubに作成する（PDMが担当）
3. Issue作成後、Designer（Claude Codeでは `designer` エージェント）が詳細設計（`detailed-design` スキル）を開始する

## 参照ドキュメント

- `docs/prd/template.md` — PRDテンプレート
- `docs/guidelines/prd-spec-writing-guidelines.md` — PRDの書き方
- `docs/guidelines/prd-spec-review-criteria.md` — PRDのレビュー観点
- `docs/guidelines/development-flow.md` — 開発フロー全体像
