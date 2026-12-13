# トランザクション管理ガイドライン

意思決定の背景は [ADR-024](../adr/ADR-024-transaction-management.md) と [ADR-047](../adr/ADR-047-repository-writes-require-transaction.md) を参照。

## 基本方針

- トランザクションは **Command系のUseCase** が管理する（ADR-022のCQRS方針と整合）
- UseCase層は `TransactionManager` インターフェース経由でトランザクションを制御し、pgxに直接依存しない
- トランザクション中の接続は `context.Context` で伝播させる
- Query系のUseCase（読み取り専用）はトランザクションを使用しない
- データを変更するクエリ（`INSERT`・`UPDATE`・`DELETE`）と、トランザクションの終了まで有効なロックを取るクエリ（`SELECT ... FOR UPDATE`・`FOR SHARE` などの行ロック、`pg_advisory_xact_lock`）は、トランザクションの中でだけ実行できる。以下ではこれらを「トランザクションを必要とするクエリ」と呼ぶ

## レイヤー別の責務

| レイヤー | 役割 |
|---|---|
| UseCase（Command） | `TransactionManager.RunInTx` を呼び出してトランザクション境界を定義する |
| Repository | Contextからトランザクション接続を取り出して使用する。トランザクションがない場合、読み取り専用のクエリはプール接続を使い、トランザクションを必要とするクエリはエラーを返す |
| Infrastructure | `TransactionManager` の実装・コンテキストへの接続格納を担う |

## Repository実装

`baseRepository`（`apps/backend/infrastructure/repository/base.go`）の2つのメソッドで、生成コードのクエリ実行オブジェクトを取得する。

| メソッド | 使うクエリ | Contextにトランザクションがない場合 |
|---|---|---|
| `querier(ctx)` | 読み取り専用のクエリ | プール接続を使う |
| `txQuerier(ctx)` | トランザクションを必要とするクエリ | `errNoTransaction` を返す |

```go
func (r *sessionRepository) DeleteByUserID(ctx context.Context, userID uuid.UUID) error {
    q, err := r.txQuerier(ctx)
    if err != nil {
        return fmt.Errorf("delete sessions by user: %w", err)
    }
    spanCtx, span := r.startDBSpan(ctx, "DELETE", sessionsTable)
    err = q.DeleteSessionsByUserID(spanCtx, toPgUUID(userID))
    endDBSpan(span, err)
    return err
}
```

`infrastructure/repository/tx_query_check_test.go` は、`db/queries/*.sql` のSQLからトランザクションを必要とするクエリを判定し、それらが `txQuerier` の戻り値以外から呼ばれていると失敗する。`querier`・`txQuerier` の外で `query.New` を呼んだり、プール接続（`pool` フィールド）や `db.GetTx` を使ったりしても失敗する。失敗した場合は、該当するクエリを `txQuerier` の戻り値から呼ぶように直す。

## UseCase（Command）の実装

`TransactionManager` をDIで受け取り、`RunInTx` でトランザクション境界を明示する。

```go
// internal/usecase/command/create_event.go
package command

import (
    "context"

    "yourproject/internal/domain/repository"
    "yourproject/internal/usecase"
)

type CreateEventCommand struct {
    // ...
}

type CreateEventUseCase struct {
    txManager       usecase.TransactionManager
    eventRepo       repository.EventRepository
    occurrenceRepo  repository.OccurrenceRepository
}

func NewCreateEventUseCase(
    txManager usecase.TransactionManager,
    eventRepo repository.EventRepository,
    occurrenceRepo repository.OccurrenceRepository,
) *CreateEventUseCase {
    return &CreateEventUseCase{
        txManager:      txManager,
        eventRepo:      eventRepo,
        occurrenceRepo: occurrenceRepo,
    }
}

func (uc *CreateEventUseCase) Execute(ctx context.Context, cmd CreateEventCommand) error {
    return uc.txManager.RunInTx(ctx, func(ctx context.Context) error {
        event, err := uc.eventRepo.Create(ctx, toEventParams(cmd))
        if err != nil {
            return err
        }

        for _, occ := range toOccurrenceParams(cmd, event.ID) {
            if _, err := uc.occurrenceRepo.Create(ctx, occ); err != nil {
                return err
            }
        }

        return nil
    })
}
```

トランザクションを必要とするRepositoryメソッドは、書き込みが1件だけでも `RunInTx` の中で、コールバックが受け取った `ctx` を渡して呼ぶ。トランザクションの外で書き込む例外は設けない。

`RunInTx` は入れ子にできない。コールバックの中で `RunInTx` を呼ぶと `db.ErrNestedTransaction` が返る。別のUseCaseのトランザクションの中で同じ処理を行う場合は、`RunInTx` を呼ばない関数に処理を切り出して、両方から呼ぶ。

次の場合も `RunInTx` の範囲で対応する。

| 場面 | 書き方 |
|---|---|
| 外部への送信などの後に、先に確定させたい書き込みがある | その書き込みだけを別の `RunInTx` で囲む（例: `usecase/emailnotification/deliver_next.go` の送信結果の記録） |
| クライアントの切断で書き込みを中断させたくない | `context.WithoutCancel` で作った `ctx` を `RunInTx` に渡す（例: `usecase/sso/create_authorization.go`） |
| 一意制約違反の後に読み直す | 書き込みだけを `RunInTx` で囲み、読み直しは `RunInTx` が返った後にトランザクションの外で行う。PostgreSQLでは、エラーが起きたトランザクションの中では後続のクエリを実行できない（例: `usecase/eventsubscription/subscribe_to_share.go`） |

`RunInTx` を付け忘れると、Repositoryが `errNoTransaction` を返し、ハンドラーのルート統合テストが失敗する。Commandを追加したときは、ルート統合テストで正常系を実行する。

## テスト

- UseCaseのユニットテストでは、`usecase/testutil` の `MarkingTxManager` を注入し、トランザクションを必要とするRepositoryメソッドのモックの `ctx` 引数に `testutil.InTx{}` を指定する。トランザクションの外で呼ぶことを確かめる場合は `gomock.Not(testutil.InTx{})` を指定する。`MarkingTxManager` も入れ子の `RunInTx` をエラーにする
- Repositoryの結合テストでは、トランザクションを必要とするメソッドを `db.NewPgxTxManager(testPool).RunInTx` の中で呼ぶ
