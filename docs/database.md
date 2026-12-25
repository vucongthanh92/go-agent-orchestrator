# Database schema and migrations

Use **`agent_orchestrator`** for the application, within the configured
PostgreSQL database. The local shared database remains `dev_db`; unrelated
schemas are not part of this project. API, worker and trusted administration
default to this search path, without falling back to `public`. An explicit
DSN `search_path` remains available for isolated integration tests.

```sh
export DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable'
go run ./cmd/migrate
```

The credentials above are the owner's local development connection, not a
production configuration. The migration command always targets the fixed
application schema, even if the connection URL contains another search path.

Forward SQL is embedded in the binary and ordered by filename. A transaction
lock serializes concurrent migrators. Schema creation, pending DDL and ledger
writes commit together; a failure rolls back the batch. Each
`schema_migrations` row stores filename, SHA-256 and application time. A second
invocation applies zero versions. On upgrade, run the same command once;
only new versions execute. API/worker do not run migrations automatically.

Never edit an already-applied SQL file or remove its ledger row to force a
rerun. A checksum mismatch or unknown future version blocks migration. Add a
new numbered migration for a schema change. Existing manually provisioned
tables without a ledger are not silently adopted; reconcile them explicitly
before migration. GORM AutoMigrate and automatic down migrations are not used.

## Integration tests

Tests use `agent_orchestrator_test_<case>_<run>` temporarily. They must not
truncate/reseed the real application schema. `scripts/test-postgres.sh`
creates each test schema, runs its case, then drops that schema. A trap also
cleans up after errors, INT and TERM; failed creation never grants permission
to remove a pre-existing schema. SIGKILL/host loss cannot run a cleanup trap;
an operator must inspect and remove the abandoned test schema in that case.

```sh
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=9bdb3621ab30 ./scripts/test-postgres.sh
```

The script's database URL must omit `search_path`; it supplies the exact owned
test namespace per case. Fixture checks refuse the application namespace.
Migration tests cover concurrent calls, repeated calls and changed checksums.
No test schema is retained as routine evidence; use test/CI logs instead.

## Cleanup after PR #24

Issue #28 records deletion of 76 legacy project-created schemas under the
specific `m2_*_check_*` and `m5_*_check_*` families. They contained only project
fixture structures. The unrelated schemas `chat-service`, `cron-service`,
`payment-gateway`, `public`, `shortbit`, and `user-service` were preserved.
Do not use a broad `m2_%`/`m5_%` drop rule against a shared database.

The two synthetic fixture PRs #26 and #27 were closed after owner merge of
#24. Their database test runs were disposable; no fixture data is imported
into the application schema.

Validation for issue #28: Go unit/race/vet passed; twelve PostgreSQL 16.13
integration cases passed. Two concurrent migrators applied eleven versions
exactly once; a later replay applied zero. The real application schema also
reported eleven then zero applied versions. A deliberately failing test command
(exit 91) exercised the cleanup trap, after which the test-schema count was
zero. The application has no seeded tasks or fixture users.
