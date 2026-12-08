# baseveo-go

Go library shared by Baseveo's services and the CLI. Usage in `README.md`.

## Commands

- `make test`: unit tests, without a database
- `make test-integration`: on a real Postgres; requires `BASEVEO_GO_TEST_DATABASE_URL` pointing to a throwaway database, as a superuser
- `make check`: lint and unit tests, to run before handing in a change
- CI (`.github/workflows/check.yml`, on every push to `main` and every pull request): lint, `make test` and `go build ./...`, then `make test-integration` on a throwaway Postgres 18
- DCO (`.github/workflows/dco.yml`, on every pull request): fails if a commit is not signed off by its own author; rules in `CONTRIBUTING.md` of `Baseveo/.github`

## Rules

- Only code present in at least three services, or needed by several of them to coordinate (migration lock, roles), goes here.
- Every change is released with a `vX.Y.Z` tag, then each service runs `go get`, `go mod tidy` and `go mod vendor`. No breaking change without a new major tag.
- `migrate/roles.sql` is replayed on every start: it must stay idempotent.
- HTTP error responses follow decision 0016: any error code shared by the services goes through `httperror` (and `suggest`, `pgcondition`), not through a copy in the service.

## Conventions

- Imports grouped as stdlib, external, then `github.com/baseveo`.
- Table-driven tests with testify; integration tests behind the `integration` tag.
