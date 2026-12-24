# baseveo-go

Go code shared by Baseveo's services. A library, not a service: nothing runs here.

Part of [Baseveo](https://github.com/Baseveo), an open source backend-as-a-service platform.

## Packages

- `migrate`: applies a service's embedded SQL migrations, in file name order, in one transaction, and records them in `<schema>.schema_migrations`. With `EnsureRoles`, it first creates the `anon`, `authenticated` and `service_role` roles and the functions `baseveo.user_id()`, `baseveo.role()`, `baseveo.user_metadata()` and `baseveo.app_metadata()` (`jsonb`, `{}` without a token), and `baseveo.jwt()` (all the token's claims, `{}` without a token), `baseveo.aal()` (`aal1` or `aal2`, `null` without a token) and `baseveo.is_anonymous()`. All services take the same lock: two services starting together on an empty database do not get in each other's way.

```go
//go:embed migrations/*.sql
var migrationFiles embed.FS

files, err := fs.Sub(migrationFiles, "migrations")
// ...
err = migrate.Run(ctx, pool, migrate.Plan{Schema: "storage", Files: files, EnsureRoles: true})
```

  Each applied migration is recorded with the SHA-256 of its content (`sha256` column, added to older tables on the next run). Under the lock, before applying anything, `Run` compares every file with what was recorded and returns `ErrChanged` when an applied migration's content differs: nothing new is applied. Never edit an applied migration. Put its applied content back and write the change in a new migration. Migrations recorded before digests existed stay unverified: `Run` never records a digest for them afterwards, since nothing proves which content was applied.

  `Status` is the read-only diagnostic: without writing and without the lock, it gives each migration's state, `pending`, `applied` (same content), `unverified` (recorded without a digest), `changed` or `missing` (recorded, file gone), with the file's and the recorded digests. A tool that asks for confirmation shows the pending migrations from `Status`, then passes them, with their digests, as `Plan.Expected`. Under the lock, `Run` applies them only if the pending migrations are still exactly these: a file changed, a migration added or one applied meanwhile returns `ErrPlanChanged`, and nothing is applied.

- `callerrole`: runs work in a transaction with the caller's role (`SET LOCAL ROLE`) and their identity visible to policies through `baseveo.user_id()`, `baseveo.role()`, `baseveo.user_metadata()`, `baseveo.app_metadata()` and `baseveo.jwt()` (with `Caller.Claims`), with a per-request timeout. Nothing leaks to the pool's other requests.

```go
err := callerrole.Run(ctx, pool, callerrole.Caller{Role: callerrole.Authenticated, UserID: id}, 10*time.Second,
	func(transaction pgx.Tx) error { return transaction.QueryRow(ctx, statement).Scan(&result) })
```

  The pool should connect as a login role that can reach nothing but the three request roles: `NOINHERIT`, a member of `anon`, `authenticated` and `service_role` only, owning nothing, without `SUPERUSER`, `BYPASSRLS`, `REPLICATION`, `CREATEROLE` or `CREATEDB`. A project's policies and functions run inside these transactions, and a `RESET ROLE` there returns to that login role, never to the owner of the project's tables. `CheckLoginRole` verifies this and returns `ErrUnsafeLoginRole` with every problem it found; services call it at start-up and refuse to serve otherwise.

```sql
CREATE ROLE baseveo_authenticator LOGIN NOINHERIT PASSWORD '…';
GRANT anon, authenticated, service_role TO baseveo_authenticator;
```

- `gatewayauth`: only lets the gateway through. The gateway sends each service its own secret in `X-Baseveo-Gateway-Secret`; without this secret, a request gets 401, even if it carries identity headers. The secret is removed before the handler. `/healthz` stays outside the guard.
  `New` refuses a secret shorter than 32 bytes or containing `change-me` in any case (`ErrWeakSecret`, `ErrPlaceholderSecret`), so a service started from an unedited example file stops; `IsPlaceholder` applies the same rule to other keys.

```go
guard, err := gatewayauth.New(settings.GatewaySecret) // GATEWAY_SECRET, at least 32 bytes
// ...
router := http.NewServeMux()
router.Handle("GET /healthz", health.NewHandler("rest"))
router.Handle("/", guard.Wrap(api))
```

- `readiness`: `GET /readyz` says whether the service can serve requests now, while `/healthz` only says that its process runs. A service gives it a check for each thing it cannot work without. The answer is 200, or 503 as soon as one check fails:

```json
{"service":"realtime","status":"unavailable","version":"v1.2.3","checks":{"database":"ready","replication":"unavailable"}}
```

  The checks run at the same time, for 2 seconds at most, and their result is reused for 1 second, however many probes ask. The answer never says why a check fails: the reason is logged, when it starts failing and when it passes again. `/readyz` stays outside the guard, like `/healthz`, so check names must be plain words. An unavailable dependency must not make an orchestrator restart the service, which would not repair it: liveness is for restarts, readiness for traffic and start order.

  `Probe` asks a service on the same machine, for the health check of images that hold no shell or `curl`. Each service runs it as `<service> healthcheck`, whose exit code is 1 when it is not ready.

```go
router.Handle("GET "+readiness.Path, readiness.NewHandler("rest", version, slog.Default(),
	readiness.Check{Name: "database", Run: pool.Ping}))
// ...
if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
	err := readiness.Probe(context.Background(), port) // "not ready: status 503, failing: database"
}
```

- `accesstoken`: signs and verifies users' access tokens with a hybrid ML-DSA-65 + Ed25519 signature. A token is only valid if both signatures are. Only `baseveo-auth` holds the private key (`JWT_SIGNING_KEY`); services that verify tokens only have the public keys (`JWT_PUBLIC_KEYS`, comma-separated during a rotation). Each token names its key in the `kid` header.

```go
key, err := accesstoken.ParsePrivateKey(os.Getenv("JWT_SIGNING_KEY"))
// ...
value, err := accesstoken.Sign(claims, key)

keys, err := accesstoken.ParsePublicKeys(os.Getenv("JWT_PUBLIC_KEYS"))
// ...
verifier, err := accesstoken.NewVerifier(keys, issuer, time.Now)
err = verifier.Verify(value, &claims) // algorithm, key, signatures, iss, aud, exp and sub
```

A key is written `<id>.<base64url>`: the ML-DSA then Ed25519 seeds for the private key, the ML-DSA then Ed25519 public keys for the public key (about 2.6 KB). `GenerateKey(crypto/rand.Reader)` creates one; `PublicKey.JWK()` gives the form published in a JWKS. The package requires Go 1.27, the first version that provides `crypto/mldsa`.

- `httperror`: writes the JSON error responses shared by the services (`error`, `reason`, `message`, `parameter`, `position`, `expected`, `suggestion`, with `X-Content-Type-Options: nosniff`). `WithJSONErrors` answers in JSON to requests no route serves (404 `unknown_route`, or 405 with `Allow`). `BodyDecoder` reads a JSON body into a struct and refuses, with the reason, invalid JSON (`invalid_json` and `position` in characters), an unknown field (`unknown_field`, `expected` and `suggestion`), a field of the wrong type (`invalid_field_type`) or a body that is too large (413 `body_too_large`). The `error` code of an invalid request stays the service's own.

```go
api := httperror.WithJSONErrors(router) // realtime: httperror.ExpectedRoutes("/websocket")
decoder := httperror.BodyDecoder{ErrorCode: "invalid_request", MaxBytes: 1 << 20}

if !decoder.Decode(writer, request, &body) {
	return // the error response has already been sent
}
httperror.Write(writer, http.StatusBadRequest, httperror.Response{Error: "invalid_request", Message: "..."})
```

- `suggest`: `Closest(name, candidates)` gives the closest known name to a mistyped name (optimal string alignment distance, case ignored), or `""` if none is close enough.

- `requestid`: picks up the ID the gateway sets in `X-Request-Id`. `Middleware` puts it in the request's context (a value outside `[A-Za-z0-9_-]{1,64}` is ignored), `LogHandler` adds it as `request_id` to every log line written with that context, `FromContext` reads it back.

```go
slog.SetDefault(slog.New(requestid.LogHandler(slog.NewJSONHandler(os.Stderr, nil))))
router.Handle("/", requestid.Middleware(guard.Wrap(api)))
slog.ErrorContext(request.Context(), "request failed", "error", err) // carries request_id
```

- `pgcondition`: `Name(code)` gives the name the PostgreSQL manual gives to a SQLSTATE (`23505` → `unique_violation`), or its class's name otherwise, or `""`.

## Using it from a service

Services vendor the module (`vendor/` committed): their Docker images build without downloading it. To update the dependency:

```bash
go get github.com/baseveo/baseveo-go@latest && go mod tidy && go mod vendor
```

The module exists for Baseveo's own services: it makes no compatibility promise to other programs.

## Checking

```bash
make check
```

Integration tests, on a throwaway Postgres and as a superuser (they create roles):

```bash
docker run -d --rm --name baseveo-go-test-db -e POSTGRES_PASSWORD=test -p 127.0.0.1:55470:5432 postgres:18
BASEVEO_GO_TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:55470/postgres?sslmode=disable' make test-integration
docker stop baseveo-go-test-db
```

## License

Apache-2.0, see `LICENSE`. Contributions are signed off with `git commit -s` (DCO), see [CONTRIBUTING.md](https://github.com/Baseveo/.github/blob/main/CONTRIBUTING.md).
