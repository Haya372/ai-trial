package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/usecase"
)

// jst is a fixed zone rather than time.LoadLocation("Asia/Tokyo") so the
// server does not depend on the tz database; Japan has no daylight saving.
var jst = time.FixedZone("JST", 9*60*60)

const changedAtLayout = "2006-01-02 15:04 MST"

type ConfirmEmailChangeInput struct {
	Token string
}

type ConfirmEmailChangeCommand struct {
	userRepo         user.Repository
	changeRepo       emailchangerequest.Repository
	tokenRepo        passwordresettoken.Repository
	linkRepo         ssolinkrequest.Repository
	notificationRepo emailnotification.Repository
	tx               usecase.TransactionManager
	clock            usecase.Clock
	templates        emailnotification.TemplateRegistry
}

func NewConfirmEmailChangeCommand(
	ur user.Repository,
	cr emailchangerequest.Repository,
	tr passwordresettoken.Repository,
	lr ssolinkrequest.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
) *ConfirmEmailChangeCommand {
	return &ConfirmEmailChangeCommand{
		userRepo: ur, changeRepo: cr, tokenRepo: tr, linkRepo: lr, notificationRepo: nr,
		tx: tx, clock: clock, templates: templates,
	}
}

// Execute reports an unknown, used, replaced or expired link and a deleted
// account as emailchangerequest errors alike, so the response does not tell
// them apart (SPEC-014). Errors never carry the token, its hash or the new
// address (data-handling-guidelines).
func (c *ConfirmEmailChangeCommand) Execute(ctx context.Context, in ConfirmEmailChangeInput) error {
	if in.Token == "" {
		return &domain.ValidationError{}
	}

	hash := emailchangerequest.NewToken(in.Token).Hash()
	// Looked up before BEGIN to learn the user and the new address: the
	// advisory lock and the users row must be locked before the link row
	// (SPEC-014).
	found, err := c.changeRepo.FindByTokenHash(ctx, hash)
	if err != nil {
		return fmt.Errorf("find email change request: %w", err)
	}
	if found.IsExpired(c.clock.Now()) {
		return fmt.Errorf("check email change request %s: %w", found.ID(), emailchangerequest.ErrEmailChangeRequestExpired)
	}

	var taken bool
	err = c.tx.RunInTx(ctx, func(ctx context.Context) error {
		var err error
		taken, err = c.confirm(ctx, found, hash)
		return err
	})
	if errors.Is(err, user.ErrEmailTaken) {
		// The UNIQUE violation aborted the transaction, so the link is
		// deleted in a new one.
		if err := c.tx.RunInTx(ctx, func(ctx context.Context) error {
			return c.changeRepo.Delete(ctx, found.ID())
		}); err != nil {
			return fmt.Errorf("delete email change request %s: %w", found.ID(), err)
		}
		return fmt.Errorf("change email of user %s: %w", found.UserID(), user.ErrEmailTaken)
	}
	if err != nil {
		return err
	}
	if taken {
		// Returned after the commit so the link deletion is kept.
		return fmt.Errorf("check new email of user %s: %w", found.UserID(), user.ErrEmailTaken)
	}
	return nil
}

// confirm reports whether another account owns the new address instead of
// returning ErrEmailTaken, so the transaction commits the deletion of the
// link.
func (c *ConfirmEmailChangeCommand) confirm(
	ctx context.Context, found emailchangerequest.EmailChangeRequest, hash emailchangerequest.TokenHash,
) (bool, error) {
	// A row's new address never changes: a newer request inserts a row with
	// another token, so the locked lookup below finds none. The value read
	// before BEGIN is therefore the one to lock.
	if err := c.userRepo.LockEmailIgnoringCase(ctx, found.NewEmail()); err != nil {
		return false, fmt.Errorf("lock new email: %w", err)
	}
	u, err := c.userRepo.FindByIDForUpdate(ctx, found.UserID())
	if errors.Is(err, user.ErrUserNotFound) {
		return false, fmt.Errorf("lock user %s: %w", found.UserID(), emailchangerequest.ErrEmailChangeRequestNotFound)
	}
	if err != nil {
		return false, fmt.Errorf("lock user: %w", err)
	}

	req, err := c.changeRepo.FindByTokenHashForUpdate(ctx, hash)
	if err != nil {
		return false, fmt.Errorf("lock email change request: %w", err)
	}
	now := c.clock.Now()
	if req.IsExpired(now) {
		return false, fmt.Errorf("check email change request %s: %w",
			req.ID(), emailchangerequest.ErrEmailChangeRequestExpired)
	}

	owned, err := c.ownedByAnotherAccount(ctx, req.NewEmail(), u.ID())
	if err != nil {
		return false, err
	}
	if owned {
		if err := c.changeRepo.Delete(ctx, req.ID()); err != nil {
			return false, fmt.Errorf("delete email change request %s: %w", req.ID(), err)
		}
		return true, nil
	}

	return false, c.change(ctx, u, req.NewEmail(), now)
}

func (c *ConfirmEmailChangeCommand) ownedByAnotherAccount(
	ctx context.Context, email user.Email, userID uuid.UUID,
) (bool, error) {
	owners, err := c.userRepo.FindAllByEmailIgnoringCase(ctx, email)
	if err != nil {
		return false, fmt.Errorf("find users by new email: %w", err)
	}
	for _, o := range owners {
		if o.ID() != userID {
			return true, nil
		}
	}
	return false, nil
}

func (c *ConfirmEmailChangeCommand) change(ctx context.Context, u user.User, email user.Email, now time.Time) error {
	// u is the pre-change snapshot, so the notification goes to the previous
	// address (SPEC-014).
	if err := requestEmail(ctx, c.notificationRepo, c.templates, u, emailnotification.EmailKindEmailChangeNotification,
		map[string]string{emailnotification.ParamChangedAt: now.In(jst).Format(changedAtLayout)}, now); err != nil {
		return err
	}
	if err := c.userRepo.Update(ctx, u.ChangeEmail(email)); err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if err := c.changeRepo.DeleteByUserID(ctx, u.ID()); err != nil {
		return fmt.Errorf("delete email change request: %w", err)
	}
	// Links issued to the previous address must not outlive the change
	// (SPEC-014).
	if err := c.tokenRepo.DeleteByUserID(ctx, u.ID()); err != nil {
		return fmt.Errorf("delete password reset token: %w", err)
	}
	if err := c.linkRepo.DeleteByUserID(ctx, u.ID()); err != nil {
		return fmt.Errorf("delete sso link request: %w", err)
	}
	return nil
}
