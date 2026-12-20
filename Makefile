ifneq (,$(wildcard .env))
  include .env
  export
endif

.PHONY: dev/up dev/down dev/status dev/ports dev/restart-backend db/up db/down db/logs db/reset db/psql

# Start or stop this worktree's whole environment on its own ports and data (ADR-049).
dev/up:
	bash scripts/dev-env.sh up

dev/down:
	bash scripts/dev-env.sh down

dev/status:
	bash scripts/dev-env.sh status

dev/ports:
	bash scripts/dev-env.sh ports

dev/restart-backend:
	bash scripts/dev-env.sh restart-backend

# Run docker compose through mise so it gets this worktree's ports and
# COMPOSE_PROJECT_NAME from .dev-env/ports.env; without them it would act on
# another worktree's containers (ADR-049).
COMPOSE = mise exec -- docker compose

db/up:
	$(COMPOSE) up -d --wait postgres

db/down:
	$(COMPOSE) rm -sf postgres

db/logs:
	$(COMPOSE) logs -f postgres

db/reset:
	@echo "WARNING: This will destroy all data in the postgres, prometheus and grafana volumes. Ctrl+C to cancel."
	@sleep 3
	$(COMPOSE) down -v

db/psql:
	@docker info >/dev/null 2>&1 || { echo "ERROR: Docker daemon is not running." >&2; exit 1; }
	@$(COMPOSE) ps postgres --status running --quiet | grep -q . || \
		{ echo "ERROR: postgres is not running. Run 'make db/up' first." >&2; exit 1; }
	$(COMPOSE) exec postgres psql -U $${DB_USER:-postgres} $${DB_NAME:-ai_trial_dev}
