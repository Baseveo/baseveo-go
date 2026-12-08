# baseveo-go

Code Go partagé par les services de Baseveo. Une bibliothèque, pas un service : rien ne s'y lance.

Fait partie de Baseveo, une plateforme backend-as-a-service open source. Vue d'ensemble : `baseveo-docs/architecture.md`.

## Paquets

- `migrate` : applique les migrations SQL embarquées d'un service, dans l'ordre des noms de fichiers, en une transaction, et les note dans `<schéma>.schema_migrations`. Avec `EnsureRoles`, crée d'abord les rôles `anon`, `authenticated` et `service_role` et les fonctions `baseveo.user_id()`, `baseveo.role()`, `baseveo.user_metadata()` et `baseveo.app_metadata()` (`jsonb`, `{}` sans jeton), et `baseveo.jwt()` (tous les claims du jeton, `{}` sans jeton), `baseveo.aal()` (`aal1` ou `aal2`, `null` sans jeton) et `baseveo.is_anonymous()` (décision 0023). Tous les services prennent le même verrou : deux services qui démarrent ensemble sur une base vide ne se gênent pas.

```go
//go:embed migrations/*.sql
var migrationFiles embed.FS

files, err := fs.Sub(migrationFiles, "migrations")
// ...
err = migrate.Run(ctx, pool, migrate.Plan{Schema: "storage", Files: files, EnsureRoles: true})
```

- `callerrole` : exécute du travail dans une transaction avec le rôle de l'appelant (`SET LOCAL ROLE`) et son identité visible par les politiques via `baseveo.user_id()`, `baseveo.role()`, `baseveo.user_metadata()`, `baseveo.app_metadata()` et `baseveo.jwt()` (avec `Caller.Claims`), avec un délai par requête. Rien ne fuit vers les autres requêtes du pool.

```go
err := callerrole.Run(ctx, pool, callerrole.Caller{Role: callerrole.Authenticated, UserID: id}, 10*time.Second,
	func(transaction pgx.Tx) error { return transaction.QueryRow(ctx, statement).Scan(&result) })
```

- `gatewayauth` : ne laisse passer que le gateway. Il envoie à chaque service son propre secret dans `X-Baseveo-Gateway-Secret` ; sans ce secret, une requête reçoit 401, même si elle porte des en-têtes d'identité. Le secret est retiré avant le handler. `/healthz` reste hors de la garde.

```go
guard, err := gatewayauth.New(settings.GatewaySecret) // GATEWAY_SECRET, 32 octets au moins
// ...
router := http.NewServeMux()
router.Handle("GET /healthz", health.NewHandler("rest"))
router.Handle("/", guard.Wrap(api))
```

- `accesstoken` : signe et vérifie les access tokens des utilisateurs avec une signature hybride ML-DSA-65 + Ed25519 (décision 0015). Un jeton n'est valide que si les deux signatures le sont. Seul `baseveo-auth` détient la clé privée (`JWT_SIGNING_KEY`) ; les services qui vérifient les jetons n'ont que les clés publiques (`JWT_PUBLIC_KEYS`, séparées par des virgules pendant une rotation). Chaque jeton nomme sa clé dans l'en-tête `kid`.

```go
key, err := accesstoken.ParsePrivateKey(os.Getenv("JWT_SIGNING_KEY"))
// ...
value, err := accesstoken.Sign(claims, key)

keys, err := accesstoken.ParsePublicKeys(os.Getenv("JWT_PUBLIC_KEYS"))
// ...
verifier, err := accesstoken.NewVerifier(keys, issuer, time.Now)
err = verifier.Verify(value, &claims) // algorithme, clé, signatures, iss, aud, exp et sub
```

Une clé s'écrit `<id>.<base64url>` : les graines ML-DSA puis Ed25519 pour la clé privée, les clés publiques ML-DSA puis Ed25519 pour la clé publique (environ 2,6 Ko). `GenerateKey(crypto/rand.Reader)` en crée une ; `PublicKey.JWK()` donne la forme publiée dans un JWKS. Le paquet demande Go 1.27, première version qui fournit `crypto/mldsa`.

- `httperror` : écrit les réponses d'erreur JSON de la décision 0016 (`error`, `reason`, `message`, `parameter`, `position`, `expected`, `suggestion`, avec `X-Content-Type-Options: nosniff`). `WithJSONErrors` répond en JSON aux requêtes qu'aucune route ne sert (404 `unknown_route`, ou 405 avec `Allow`). `BodyDecoder` lit un corps JSON dans une structure et refuse, avec la raison, un JSON invalide (`invalid_json` et `position` en caractères), un champ inconnu (`unknown_field`, `expected` et `suggestion`), un champ du mauvais type (`invalid_field_type`) ou un corps trop gros (413 `body_too_large`). Le code `error` d'une requête invalide reste celui du service.

```go
api := httperror.WithJSONErrors(router) // realtime : httperror.ExpectedRoutes("/websocket")
decoder := httperror.BodyDecoder{ErrorCode: "invalid_request", MaxBytes: 1 << 20}

if !decoder.Decode(writer, request, &body) {
	return // la réponse d'erreur est déjà envoyée
}
httperror.Write(writer, http.StatusBadRequest, httperror.Response{Error: "invalid_request", Message: "..."})
```

- `suggest` : `Closest(nom, candidats)` donne le nom connu le plus proche d'un nom mal tapé (distance d'alignement optimal, casse ignorée), ou `""` si aucun n'est assez proche.

- `requestid` : reprend l'identifiant que le gateway pose dans `X-Request-Id`. `Middleware` le met dans le contexte de la requête (une valeur hors de `[A-Za-z0-9_-]{1,64}` est ignorée), `LogHandler` l'ajoute en `request_id` à toute ligne de log écrite avec ce contexte, `FromContext` le relit.

```go
slog.SetDefault(slog.New(requestid.LogHandler(slog.NewJSONHandler(os.Stderr, nil))))
router.Handle("/", requestid.Middleware(guard.Wrap(api)))
slog.ErrorContext(request.Context(), "request failed", "error", err) // porte request_id
```

- `pgcondition` : `Name(code)` donne le nom que le manuel PostgreSQL donne à un SQLSTATE (`23505` → `unique_violation`), ou celui de sa classe à défaut, ou `""`.

## Utiliser depuis un service

Le repo est privé. Les services vendorisent le module (`vendor/` commité) : leurs images Docker se construisent sans accès à GitHub. En local, pour mettre à jour la dépendance :

```bash
go env -w GOPRIVATE=github.com/baseveo/*
git config --global url."git@github.com:".insteadOf "https://github.com/"
go get github.com/baseveo/baseveo-go@latest && go mod tidy && go mod vendor
```

`GOPRIVATE` accepte une liste séparée par des virgules : y ajouter `github.com/baseveo/*` sans retirer les valeurs existantes. Si `GONOSUMDB` ou `GONOPROXY` sont définis, ils remplacent `GOPRIVATE` pour leur rôle : il faut aussi y ajouter `github.com/baseveo/*`, sinon `go get` cherche le module sur le proxy et la base de sommes publics et répond 404.

## Vérifier

```bash
make check
```

Tests d'intégration, sur un Postgres jetable et en superutilisateur (ils créent des rôles) :

```bash
docker run -d --rm --name baseveo-go-test-db -e POSTGRES_PASSWORD=test -p 127.0.0.1:55470:5432 postgres:18
BASEVEO_GO_TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:55470/postgres?sslmode=disable' make test-integration
docker stop baseveo-go-test-db
```

## Licence

Apache-2.0, voir `LICENSE`. Contributions signées avec `git commit -s` (DCO), voir `baseveo-docs/CONTRIBUTING.md`.
