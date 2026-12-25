package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/Haya372/ai-trial/backend/domain/user"
	accountuc "github.com/Haya372/ai-trial/backend/usecase/account"
)

type accountQueryRepository struct {
	baseRepository
}

func NewAccountQueryRepository(pool *pgxpool.Pool, tp trace.TracerProvider) accountuc.QueryService {
	return &accountQueryRepository{baseRepository{pool: pool, tracer: tp.Tracer(tracerName)}}
}

func (r *accountQueryRepository) FindByUserID(
	ctx context.Context, userID uuid.UUID,
) (accountuc.AccountReadModel, error) {
	spanCtx, span := r.startDBSpan(ctx, "SELECT", usersTable)
	rows, err := r.querier(spanCtx).FindAccountByUserID(spanCtx, toPgUUID(userID))
	endDBSpan(span, err)
	if err != nil {
		return accountuc.AccountReadModel{}, fmt.Errorf("find account: %w", err)
	}
	if len(rows) == 0 {
		return accountuc.AccountReadModel{}, user.ErrUserNotFound
	}

	account := accountuc.AccountReadModel{
		ID:          uuid.UUID(rows[0].ID.Bytes),
		Email:       rows[0].Email,
		DisplayName: rows[0].DisplayName,
		HasPassword: rows[0].HasPassword,
		Identities:  make([]accountuc.IdentityReadModel, 0, len(rows)),
	}
	// The LEFT JOIN yields a NULL enabled_at while two-factor is disabled.
	if rows[0].TwoFactorEnabledAt.Valid {
		account.TwoFactor = &accountuc.TwoFactorReadModel{
			EnabledAt:             rows[0].TwoFactorEnabledAt.Time,
			RecoveryCodeRemaining: int(rows[0].RecoveryCodeRemaining),
		}
	}
	for _, row := range rows {
		// The LEFT JOIN yields one row with a NULL provider for an account
		// without identities.
		if !row.Provider.Valid {
			continue
		}
		account.Identities = append(account.Identities, accountuc.IdentityReadModel{
			Provider: row.Provider.String,
			LinkedAt: row.LinkedAt.Time,
		})
	}
	return account, nil
}
