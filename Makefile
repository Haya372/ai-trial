ifneq (,$(wildcard .env))
  include .env
  export
endif

.PHONY: dev/up dev/down dev/status dev/ports db/up db/down db/logs db/reset db/psql

# Start or stop this worktree's whole environment on its own ports and data (ADR-049).
dev/up:
	bash scripts/dev-env.sh up

dev/down:
	bash scripts/dev-env.sh down

dev/status:
	bash scripts/dev-env.sh status

dev/ports:
	bash scripts/dev-env.sh ports

# mise exec passes this worktree's DB_PORT from .dev-env/ports.env (ADR-049).
db/up:
	mise exec -- docker compose up -d --wait postgres

db/down:
	docker compose rm -sf postgres

db/logs:
	docker compose logs -f postgres

db/reset:
	@echo "WARNING: This will destroy all data in the postgres, prometheus and grafana volumes. Ctrl+C to cancel."
	@sleep 3
	docker compose down -v

db/psql:
	@docker info >/dev/null 2>&1 || { echo "ERROR: Docker daemon is not running." >&2; exit 1; }
	@docker compose ps postgres --status running --quiet | grep -q . || \
		{ echo "ERROR: postgres is not running. Run 'make db/up' first." >&2; exit 1; }
	docker compose exec postgres psql -U $${DB_USER:-postgres} $${DB_NAME:-ai_trial_dev}
