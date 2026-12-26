package di

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/dig"

	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/emailnotification"
	"github.com/Haya372/ai-trial/backend/domain/event"
	"github.com/Haya372/ai-trial/backend/domain/eventshare"
	"github.com/Haya372/ai-trial/backend/domain/eventsubscription"
	"github.com/Haya372/ai-trial/backend/domain/freebusylink"
	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	rs "github.com/Haya372/ai-trial/backend/domain/recurringeventseries"
	"github.com/Haya372/ai-trial/backend/domain/service/occurrencetarget"
	"github.com/Haya372/ai-trial/backend/domain/service/ownedevent"
	"github.com/Haya372/ai-trial/backend/domain/service/seriesexclusion"
	"github.com/Haya372/ai-trial/backend/domain/service/validshare"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/tag"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	infraredis "github.com/Haya372/ai-trial/backend/infrastructure/redis"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/infrastructure/telemetry"
	"github.com/Haya372/ai-trial/backend/infrastructure/twofactorcrypto"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/interface/worker"
	"github.com/Haya372/ai-trial/backend/usecase"
	accountuc "github.com/Haya372/ai-trial/backend/usecase/account"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	eventuc "github.com/Haya372/ai-trial/backend/usecase/event"
	eventshareuc "github.com/Haya372/ai-trial/backend/usecase/eventshare"
	eventsubscriptionuc "github.com/Haya372/ai-trial/backend/usecase/eventsubscription"
	freebusylinkuc "github.com/Haya372/ai-trial/backend/usecase/freebusylink"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	taguc "github.com/Haya372/ai-trial/backend/usecase/tag"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const serviceName = "ai-trial-backend"

func NewContainer(ctx context.Context) (*dig.Container, error) {
	c := dig.New()
	for _, p := range providers(ctx) {
		if err := c.Provide(p); err != nil {
			return nil, fmt.Errorf("provide: %w", err)
		}
	}
	// Eagerly validate the template registry so that a bad template text
	// fails at startup instead of on the first email send.
	if err := c.Invoke(func(emailnotification.TemplateRegistry) {}); err != nil {
		return nil, fmt.Errorf("validate template registry: %w", err)
	}
	// Resolve WEB_APP_ORIGIN here so a missing or malformed value is reported
	// before run connects to the database and starts telemetry.
	if err := c.Invoke(func(authuc.WebAppOrigin) {}); err != nil {
		return nil, fmt.Errorf("validate WEB_APP_ORIGIN: %w", err)
	}
	// Report a misconfigured IdP at startup. This does not contact the IdP,
	// so an unreachable IdP does not stop the backend (ADR-043).
	if err := c.Invoke(func(*sso.IdentityProviderRegistry) {}); err != nil {
		return nil, fmt.Errorf("validate identity providers: %w", err)
	}
	// Report a missing or malformed REDIS_URL at startup. Building the client
	// does not connect, so an unreachable Redis does not stop the backend
	// (ADR-045).
	if err := c.Invoke(func(*redis.Client) {}); err != nil {
		return nil, fmt.Errorf("validate REDIS_URL: %w", err)
	}
	// Without the master keys no two-factor user can sign in, so a missing
	// or malformed value stops the backend at startup (ADR-051 decision 6).
	if err := c.Invoke(func(twofactorcrypto.MasterKeys) {}); err != nil {
		return nil, fmt.Errorf("validate TWO_FACTOR_MASTER_KEYS: %w", err)
	}
	return c, nil
}

// providers lists every constructor registered in the container. It is
// separate from NewContainer so that tests can check the dependency graph
// with dig.DryRun without connecting to the database.
func providers(ctx context.Context) []any {
	return []any{
		func() context.Context { return ctx },
		newTelemetry,
		tracerProviderOf,
		meterProviderOf,
		metricsReaderOf,
		newLogger,
		newPool,
		newTxManager,
		newClock,
		newWebAppOrigin,
		newIdentityProviderRegistry,
		newIdentityProviderLookup,
		newRedisClient,
		newRateLimiter,
		newTrustedProxies,
		repository.NewEmailNotificationRepository,
		newEmailSenderWorker,
		repository.NewUserRepository,
		repository.NewSessionRepository,
		repository.NewAccountQueryRepository,
		repository.NewSSOLinkQueryRepository,
		repository.NewEventQueryRepository,
		repository.NewEventRepository,
		repository.NewTagQueryRepository,
		repository.NewTagRepository,
		repository.NewEventShareRepository,
		repository.NewEventSubscriptionRepository,
		repository.NewRecurringEventSeriesRepository,
		repository.NewPasswordResetTokenRepository,
		repository.NewSSOAuthorizationRepository,
		repository.NewUserIdentityRepository,
		repository.NewSSOLinkRequestRepository,
		repository.NewEmailChangeRequestRepository,
		repository.NewTwoFactorCredentialRepository,
		repository.NewTotpRegistrationRepository,
		repository.NewTwoFactorChallengeRepository,
		repository.NewFreeBusyLinkQueryRepository,
		repository.NewFreeBusyLinkRepository,
		repository.NewFreeBusyLinkViewQueryRepository,
		repository.NewFreeBusyQueryRepository,
		newTwoFactorMasterKeys,
		twofactorcrypto.NewSecretCipher,
		twofactorcrypto.NewRecoveryCodeHasher,
		emailnotification.NewDefaultTemplateRegistry,
		ownedevent.NewFinder,
		occurrencetarget.NewLocker,
		seriesexclusion.NewDecider,
		validshare.NewFinder,
		newGetShareByTokenExecutor,
		newSubscribeToShareExecutor,
		newDeleteSubscriptionExecutor,
		newSignupExecutor,
		newLoginExecutor,
		newLogoutExecutor,
		newGetAccountExecutor,
		newRequestPasswordResetExecutor,
		newResetPasswordExecutor,
		newReauthenticatePasswordExecutor,
		newChangePasswordExecutor,
		newSetupPasswordExecutor,
		newDisableTwoFactorExecutor,
		newCompleteTwoFactorLoginExecutor,
		newWithdrawAccountExecutor,
		newRequestEmailChangeExecutor,
		newConfirmEmailChangeExecutor,
		newListEventsExecutor,
		newSearchEventsExecutor,
		newCreateEventExecutor,
		newUpdateEventExecutor,
		newDeleteEventExecutor,
		newCreateShareExecutor,
		newListTagsExecutor,
		newCreateTagExecutor,
		newUpdateTagExecutor,
		newDeleteTagExecutor,
		newListFreeBusyLinksExecutor,
		newDeleteFreeBusyLinkExecutor,
		newIssueFreeBusyLinkExecutor,
		newViewFreeBusyExecutor,
		newGetCurrentLinkExecutor,
		newCancelLinkExecutor,
		newCreateAuthorizationExecutor,
		newLinkIdentityExecutor,
		newCompleteAuthorizationExecutor,
		newUnlinkIdentityExecutor,
		newStartRegistrationExecutor,
		newEnableTwoFactorExecutor,
		newReissueRecoveryCodesExecutor,
		handler.NewHealthHandler,
		handler.NewAuthHandler,
		handler.NewAccountHandler,
		handler.NewPasswordResetHandler,
		handler.NewEventHandler,
		handler.NewEventSearchHandler,
		handler.NewEventShareHandler,
		handler.NewShareHandler,
		handler.NewEventSubscriptionHandler,
		handler.NewTagHandler,
		handler.NewFreeBusyLinkHandler,
		handler.NewFreeBusyHandler,
		handler.NewSSOLinkHandler,
		handler.NewSSOAuthorizationHandler,
		handler.NewSSOCallbackHandler,
		handler.NewReauthenticationHandler,
		handler.NewPasswordHandler,
		handler.NewEmailChangeHandler,
		handler.NewWithdrawalHandler,
		handler.NewIdentityHandler,
		handler.NewTwoFactorHandler,
		handler.NewTwoFactorLoginHandler,
		newRouter,
	}
}

func newTelemetry(ctx context.Context) (telemetry.Providers, error) {
	p, err := telemetry.Init(ctx, telemetry.Config{
		ServiceName:  serviceName,
		OTLPEndpoint: os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
	})
	if err != nil {
		return telemetry.Providers{}, fmt.Errorf("init telemetry: %w", err)
	}
	return p, nil
}

func tracerProviderOf(p telemetry.Providers) trace.TracerProvider { return p.Tracer }

func meterProviderOf(p telemetry.Providers) metric.MeterProvider { return p.Meter }

func metricsReaderOf(p telemetry.Providers) *sdkmetric.ManualReader { return p.Reader }

func newLogger() *slog.Logger {
	return newLoggerTo(os.Stdout)
}

// newLoggerTo also installs the logger as the OTel global error handler, so
// errors passed to otel.Handle are logged as structured JSON. Every component
// that calls otel.Handle while being built (the worker, the router's metrics
// middleware) depends on the logger, so the handler is set before they run.
func newLoggerTo(w io.Writer) *slog.Logger {
	logger := slog.New(telemetry.NewTraceLogHandler(slog.NewJSONHandler(w, nil)))
	otel.SetErrorHandler(telemetry.NewSlogErrorHandler(logger))
	return logger
}

func newPool(ctx context.Context, logger *slog.Logger) (*pgxpool.Pool, error) {
	dsn := os.Getenv("DATABASE_URL")
	pool, err := db.NewPool(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	logger.Info("connected to database")
	return pool, nil
}

func newTxManager(pool *pgxpool.Pool) usecase.TransactionManager {
	return db.NewPgxTxManager(pool)
}

func newEmailSenderWorker(
	repo emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	logger *slog.Logger,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
	registry emailnotification.TemplateRegistry,
) (*worker.EmailSenderWorker, error) {
	return BuildEmailSenderWorker(nil, EmailWorkerDeps{
		Repo:           repo,
		Registry:       registry,
		Tx:             tx,
		Clock:          clock,
		Logger:         logger,
		TracerProvider: tp,
		MeterProvider:  mp,
	})
}

func newClock() usecase.Clock {
	return usecase.RealClock{}
}

func newSignupExecutor(
	ur user.Repository,
	sr session.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.SignupExecutor {
	return authuc.NewSignupCommand(ur, sr, tx, clock)
}

func newTwoFactorMasterKeys() (twofactorcrypto.MasterKeys, error) {
	k, err := twofactorcrypto.ParseMasterKeys(os.Getenv("TWO_FACTOR_MASTER_KEYS"))
	if err != nil {
		return twofactorcrypto.MasterKeys{}, fmt.Errorf("load two-factor master keys: %w", err)
	}
	return k, nil
}

func newWebAppOrigin() (authuc.WebAppOrigin, error) {
	o, err := authuc.NewWebAppOrigin(os.Getenv("WEB_APP_ORIGIN"))
	if err != nil {
		return authuc.WebAppOrigin{}, fmt.Errorf("load web app origin: %w", err)
	}
	return o, nil
}

func newLoginExecutor(
	ur user.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	tcr tfc.Repository,
	chr twofactorchallenge.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) handler.LoginExecutor {
	return authuc.NewLoginCommand(authuc.LoginDeps{
		Users: ur, Sessions: sr, Notifications: nr, Credentials: tcr, Challenges: chr,
		Tx: tx, Clock: clock, Templates: templates, Origin: origin,
	})
}

func newLogoutExecutor(sr session.Repository, tx usecase.TransactionManager) handler.LogoutExecutor {
	return authuc.NewLogoutCommand(sr, tx)
}

func newGetAccountExecutor(s accountuc.QueryService, clock usecase.Clock) handler.GetAccountExecutor {
	return accountuc.NewGetAccountQuery(s, clock)
}

func newRequestPasswordResetExecutor(
	ur user.Repository,
	tr passwordresettoken.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) handler.RequestPasswordResetExecutor {
	return authuc.NewRequestPasswordResetCommand(ur, tr, nr, tx, clock, templates, origin)
}

func newResetPasswordExecutor(
	ur user.Repository,
	tr passwordresettoken.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	chr twofactorchallenge.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.ResetPasswordExecutor {
	return authuc.NewResetPasswordCommand(ur, tr, sr, cr, chr, tx, clock)
}

func newConfirmEmailChangeExecutor(
	ur user.Repository,
	cr emailchangerequest.Repository,
	tr passwordresettoken.Repository,
	lr ssolinkrequest.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
) handler.ConfirmEmailChangeExecutor {
	return authuc.NewConfirmEmailChangeCommand(ur, cr, tr, lr, nr, tx, clock, templates)
}

func newReauthenticatePasswordExecutor(
	ur user.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) handler.ReauthenticatePasswordExecutor {
	return authuc.NewReauthenticatePasswordCommand(ur, sr, nr, tx, clock, templates, origin)
}

func newReissueRecoveryCodesExecutor(
	ur user.Repository,
	cr tfc.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	cipher totp.SecretCipher,
	hasher tfc.RecoveryCodeHasher,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) handler.ReissueRecoveryCodesExecutor {
	return authuc.NewReissueRecoveryCodesCommand(ur, cr, nr, tx, clock, cipher, hasher, templates, origin)
}

func newChangePasswordExecutor(
	ur user.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	chr twofactorchallenge.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) handler.ChangePasswordExecutor {
	return authuc.NewChangePasswordCommand(ur, sr, cr, chr, nr, tx, clock, templates, origin)
}

func newDisableTwoFactorExecutor(
	ur user.Repository,
	cr tfc.Repository,
	rr totpregistration.Repository,
	chr twofactorchallenge.Repository,
	nr emailnotification.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
	cipher totp.SecretCipher,
	hasher tfc.RecoveryCodeHasher,
) handler.DisableTwoFactorExecutor {
	return authuc.NewDisableTwoFactorCommand(authuc.DisableTwoFactorDeps{
		Users: ur, Credentials: cr, Registrations: rr, Challenges: chr, Notifications: nr,
		Tx: tx, Clock: clock, Templates: templates, Origin: origin, Cipher: cipher, Hasher: hasher,
	})
}

func newCompleteTwoFactorLoginExecutor(
	ur user.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	cr tfc.Repository,
	chr twofactorchallenge.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
	cipher totp.SecretCipher,
	hasher tfc.RecoveryCodeHasher,
) handler.CompleteTwoFactorLoginExecutor {
	return authuc.NewCompleteTwoFactorLoginCommand(authuc.CompleteTwoFactorLoginDeps{
		Users: ur, Sessions: sr, Notifications: nr, Credentials: cr, Challenges: chr,
		Tx: tx, Clock: clock, Templates: templates, Origin: origin, Cipher: cipher, Hasher: hasher,
	})
}

func newSetupPasswordExecutor(
	ur user.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	chr twofactorchallenge.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.SetupPasswordExecutor {
	return authuc.NewSetupPasswordCommand(ur, sr, cr, chr, tx, clock)
}

func newWithdrawAccountExecutor(
	ur user.Repository,
	sr session.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.WithdrawAccountExecutor {
	return authuc.NewWithdrawAccountCommand(ur, sr, tx, clock)
}

func newRequestEmailChangeExecutor(
	ur user.Repository,
	sr session.Repository,
	cr emailchangerequest.Repository,
	nr emailnotification.Repository,
	limiter ratelimit.Limiter,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
	logger *slog.Logger,
) handler.RequestEmailChangeExecutor {
	return authuc.NewRequestEmailChangeCommand(ur, sr, cr, nr, limiter, tx, clock, templates, origin, logger)
}

func newUnlinkIdentityExecutor(
	registry *sso.IdentityProviderRegistry,
	ur user.Repository,
	sr session.Repository,
	ir useridentity.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.UnlinkIdentityExecutor {
	return sso.NewUnlinkIdentityCommand(registry, ur, sr, ir, tx, clock)
}

func newStartRegistrationExecutor(
	ur user.Repository,
	sr session.Repository,
	cr tfc.Repository,
	rr totpregistration.Repository,
	cipher totp.SecretCipher,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.StartRegistrationExecutor {
	return twofactor.NewStartRegistrationCommand(ur, sr, cr, rr, cipher, tx, clock)
}

func newEnableTwoFactorExecutor(
	ur user.Repository,
	cr tfc.Repository,
	rr totpregistration.Repository,
	nr emailnotification.Repository,
	cipher totp.SecretCipher,
	hasher tfc.RecoveryCodeHasher,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.EnableTwoFactorExecutor {
	return twofactor.NewEnableCommand(ur, cr, rr, nr, cipher, hasher, templates, origin, tx, clock)
}

func newListEventsExecutor(s eventuc.QueryService) handler.ListEventsExecutor {
	return eventuc.NewListEventsQuery(s)
}

func newSearchEventsExecutor(s eventuc.QueryService) handler.SearchEventsExecutor {
	return eventuc.NewSearchEventsQuery(s)
}

func newCreateEventExecutor(
	r event.Repository, sr rs.Repository, tr tag.Repository, tx usecase.TransactionManager,
) handler.CreateEventExecutor {
	return eventuc.NewCreateEventCommand(r, sr, tr, tx)
}

func newUpdateEventExecutor(
	r event.Repository,
	sr rs.Repository,
	tr tag.Repository,
	target *occurrencetarget.Locker,
	exclusion *seriesexclusion.Decider,
	tx usecase.TransactionManager,
) handler.UpdateEventExecutor {
	return eventuc.NewUpdateEventCommand(r, sr, tr, target, exclusion, tx)
}

func newDeleteEventExecutor(
	r event.Repository,
	sr rs.Repository,
	target *occurrencetarget.Locker,
	exclusion *seriesexclusion.Decider,
	tx usecase.TransactionManager,
) handler.DeleteEventExecutor {
	return eventuc.NewDeleteEventCommand(r, sr, target, exclusion, tx)
}

func newListTagsExecutor(s taguc.QueryService) handler.ListTagsExecutor {
	return taguc.NewListTagsQuery(s)
}

func newCreateTagExecutor(r tag.Repository, tx usecase.TransactionManager) handler.CreateTagExecutor {
	return taguc.NewCreateTagCommand(r, tx)
}

func newUpdateTagExecutor(r tag.Repository, tx usecase.TransactionManager) handler.UpdateTagExecutor {
	return taguc.NewUpdateTagCommand(r, tx)
}

func newDeleteTagExecutor(r tag.Repository, tx usecase.TransactionManager) handler.DeleteTagExecutor {
	return taguc.NewDeleteTagCommand(r, tx)
}

func newListFreeBusyLinksExecutor(
	s freebusylinkuc.LinkQueryService, clock usecase.Clock,
) handler.ListFreeBusyLinksExecutor {
	return freebusylinkuc.NewListLinksQuery(s, clock)
}

func newDeleteFreeBusyLinkExecutor(
	r freebusylink.Repository, tx usecase.TransactionManager,
) handler.DeleteFreeBusyLinkExecutor {
	return freebusylinkuc.NewDeleteLinkCommand(r, tx)
}

func newIssueFreeBusyLinkExecutor(
	r freebusylink.Repository, tx usecase.TransactionManager, clock usecase.Clock,
) handler.IssueFreeBusyLinkExecutor {
	return freebusylinkuc.NewIssueLinkCommand(r, tx, clock)
}

func newViewFreeBusyExecutor(
	l freebusylinkuc.ViewLinkQueryService, b freebusylinkuc.BusyQueryService, clock usecase.Clock,
) handler.ViewFreeBusyExecutor {
	return freebusylinkuc.NewViewFreeBusyQuery(l, b, clock)
}

func newCreateShareExecutor(
	owned *ownedevent.Finder, sr eventshare.Repository, tx usecase.TransactionManager,
) handler.CreateShareExecutor {
	return eventshareuc.NewCreateShareCommand(owned, sr, tx)
}

func newGetShareByTokenExecutor(
	vs *validshare.Finder,
	qs eventuc.QueryService,
	s eventsubscription.Repository,
) handler.GetShareByTokenExecutor {
	return eventshareuc.NewGetShareByTokenQuery(vs, qs, s)
}

func newSubscribeToShareExecutor(
	vs *validshare.Finder,
	qs eventuc.QueryService,
	s eventsubscription.Repository,
	tx usecase.TransactionManager,
) handler.SubscribeToShareExecutor {
	return eventsubscriptionuc.NewSubscribeToShareCommand(vs, qs, s, tx)
}

func newDeleteSubscriptionExecutor(
	s eventsubscription.Repository, tx usecase.TransactionManager, logger *slog.Logger,
) handler.DeleteSubscriptionExecutor {
	return eventsubscriptionuc.NewDeleteSubscriptionCommand(s, tx, logger)
}

func newGetCurrentLinkExecutor(s sso.LinkQueryService, clock usecase.Clock) handler.GetCurrentLinkExecutor {
	return sso.NewGetCurrentLinkQuery(s, clock)
}

func newCancelLinkExecutor(r ssolinkrequest.Repository, tx usecase.TransactionManager) handler.CancelLinkExecutor {
	return sso.NewCancelLinkCommand(r, tx)
}

func newCreateAuthorizationExecutor(
	registry *sso.IdentityProviderRegistry,
	r ssoauthorization.Repository,
	tx usecase.TransactionManager,
	limiter ratelimit.Limiter,
	clock usecase.Clock,
	logger *slog.Logger,
) handler.CreateAuthorizationExecutor {
	return sso.NewCreateAuthorizationCommand(registry, r, tx, limiter, clock, logger)
}

func newIdentityProviderLookup(r *sso.IdentityProviderRegistry) handler.IdentityProviderLookup {
	return r
}

func newCompleteAuthorizationExecutor(
	registry *sso.IdentityProviderRegistry,
	authRepo ssoauthorization.Repository,
	identityRepo useridentity.Repository,
	userRepo user.Repository,
	sessionRepo session.Repository,
	linkRepo ssolinkrequest.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
) handler.CompleteAuthorizationExecutor {
	return sso.NewCompleteAuthorizationCommand(
		registry, authRepo, identityRepo, userRepo, sessionRepo, linkRepo, tx, clock,
	)
}

func newLinkIdentityExecutor(
	lr ssolinkrequest.Repository,
	ur user.Repository,
	ir useridentity.Repository,
	sr session.Repository,
	nr emailnotification.Repository,
	cr tfc.Repository,
	tx usecase.TransactionManager,
	clock usecase.Clock,
	cipher totp.SecretCipher,
	templates emailnotification.TemplateRegistry,
	origin authuc.WebAppOrigin,
) handler.LinkIdentityExecutor {
	return sso.NewLinkIdentityCommand(lr, ur, ir, sr, nr, cr, tx, clock, cipher, templates, origin)
}

// errMissingRedisURL is returned when REDIS_URL is not set (ADR-045, decision 1).
var errMissingRedisURL = errors.New("REDIS_URL is required")

// newRedisClient creates a Redis client from REDIS_URL (ADR-045, decision 1 and 2).
// It fails at startup if the URL is missing or invalid. It does not ping Redis
// on startup (ADR-045, decision 2). cmd/server closes the client after the
// HTTP server has drained in-flight requests.
func newRedisClient() (*redis.Client, error) {
	url := os.Getenv("REDIS_URL")
	if url == "" {
		return nil, errMissingRedisURL
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	opts.DialTimeout = 2 * time.Second
	opts.ReadTimeout = 1 * time.Second
	opts.WriteTimeout = 1 * time.Second
	return redis.NewClient(opts), nil
}

func newRateLimiter(client *redis.Client) ratelimit.Limiter {
	return infraredis.NewRedisLimiter(client)
}

// newTrustedProxies parses TRUSTED_PROXIES from the environment (ADR-046,
// decision 1). An invalid value fails the startup.
func newTrustedProxies() (trustedProxies, error) {
	prefixes, err := mw.ParseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return nil, fmt.Errorf("parse TRUSTED_PROXIES: %w", err)
	}
	return trustedProxies(prefixes), nil
}

// trustedProxies is a named type so dig can distinguish it from []netip.Prefix
// returned by other providers (there are none today, but the named type keeps
// the dependency graph unambiguous).
type trustedProxies []netip.Prefix

func newRouter(
	health *handler.HealthHandler,
	auth *handler.AuthHandler,
	account *handler.AccountHandler,
	pwReset *handler.PasswordResetHandler,
	ev *handler.EventHandler,
	evSearch *handler.EventSearchHandler,
	es *handler.EventShareHandler,
	share *handler.ShareHandler,
	sub *handler.EventSubscriptionHandler,
	tg *handler.TagHandler,
	fbl *handler.FreeBusyLinkHandler,
	fb *handler.FreeBusyHandler,
	ssoLink *handler.SSOLinkHandler,
	ssoAuthz *handler.SSOAuthorizationHandler,
	ssoCallback *handler.SSOCallbackHandler,
	reauth *handler.ReauthenticationHandler,
	password *handler.PasswordHandler,
	emailChange *handler.EmailChangeHandler,
	withdrawal *handler.WithdrawalHandler,
	identity *handler.IdentityHandler,
	twoFactor *handler.TwoFactorHandler,
	twoFactorLogin *handler.TwoFactorLoginHandler,
	sessRepo session.Repository,
	userRepo user.Repository,
	logger *slog.Logger,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
	metricsReader *sdkmetric.ManualReader,
	proxies trustedProxies,
) *chi.Mux {
	r := chi.NewRouter()
	r.Use(mw.Tracing(tp))
	r.Use(mw.Metrics(mp))
	r.Use(mw.AccessLog(logger))
	r.Use(mw.ClientIP([]netip.Prefix(proxies)))
	r.Use(mw.LimitRequestBody(mw.MaxRequestBodyBytes))
	r.Get("/health", health.ServeHTTP)
	r.With(mw.RequireMetricsToken(os.Getenv("METRICS_BEARER_TOKEN"))).
		Handle("/metrics", telemetry.NewMetricsHandler(metricsReader))
	r.Post("/auth/signup", auth.Signup)
	r.Post("/auth/login", auth.Login)
	r.Post("/auth/login/two-factor", twoFactorLogin.CompleteLogin)
	r.Post("/auth/email-change", emailChange.ConfirmEmailChange)
	r.Post("/auth/password-reset", pwReset.ResetPassword)
	r.Post("/auth/password-reset/requests", pwReset.RequestPasswordReset)
	// OptionalAuth: login stays public, but reauth needs the session user (SPEC-014).
	r.With(mw.OptionalAuth(sessRepo, userRepo, logger)).
		Post("/auth/sso/{provider}/authorizations", ssoAuthz.CreateAuthorization)
	r.Get("/auth/sso/links/current", ssoLink.GetCurrentLink)
	r.Post("/auth/sso/links/current", ssoLink.CompleteLink)
	r.Delete("/auth/sso/links/current", ssoLink.CancelLink)
	r.Post("/auth/sso/{provider}/callback", ssoCallback.Callback)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/auth/logout", auth.Logout)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me", auth.GetMe)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/auth/me/account", account.GetAccount)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Post("/auth/me/reauthentications", reauth.ReauthenticateWithPassword)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/auth/me/password", password.ChangePassword)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/auth/me/password-setup", password.SetupPassword)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Post("/auth/me/two-factor-authentication", twoFactor.EnableTwoFactor)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Delete("/auth/me/two-factor-authentication", twoFactor.DisableTwoFactor)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Post("/auth/me/email-change-requests", emailChange.RequestEmailChange)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Post("/auth/me/two-factor-authentication/recovery-codes", twoFactor.ReissueRecoveryCodes)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/auth/me", withdrawal.WithdrawAccount)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Delete("/auth/me/identities/{provider}", identity.UnlinkIdentity)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).
		Post("/auth/me/two-factor-authentication/registrations", twoFactor.StartRegistration)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/events", ev.ServeHTTP)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/events/search", evSearch.SearchEvents)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/events", ev.CreateEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Put("/events/{id}", ev.UpdateEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/events/{id}", ev.DeleteEvent)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/events/{id}/shares", es.CreateShare)
	r.With(mw.OptionalAuth(sessRepo, userRepo, logger)).Get("/shares/{token}", share.GetShareByToken)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/shares/{token}/subscriptions", sub.SubscribeToShare)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/subscriptions/{id}", sub.DeleteSubscription)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/tags", tg.ListTags)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/tags", tg.CreateTag)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Put("/tags/{id}", tg.UpdateTag)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/tags/{id}", tg.DeleteTag)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/free-busy-links", fbl.ListFreeBusyLinks)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Post("/free-busy-links", fbl.IssueFreeBusyLink)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Delete("/free-busy-links/{id}", fbl.DeleteFreeBusyLink)
	r.With(mw.RequireAuth(sessRepo, userRepo, logger)).Get("/free-busy/{token}", fb.GetFreeBusy)
	return r
}
