# baseveo-go

Code Go partagé par les services de Baseveo. Une bibliothèque, pas un service : rien ne s'y lance.

Fait partie de Baseveo, une plateforme backend-as-a-service open source. Vue d'ensemble : `baseveo-docs/architecture.md`.

## Paquets

- `migrate` : applique les migrations SQL embarquées d'un service, dans l'ordre des noms de fichiers, en une transaction, et les note dans `<schéma>.schema_migrations`. Avec `EnsureRoles`, crée d'abord les rôles `anon`, `authenticated` et `service_role` et les fonctions `baseveo.user_id()` et `baseveo.role()`. Tous les services prennent le même verrou : deux services qui démarrent ensemble sur une base vide ne se gênent pas.

```go
//go:embed migrations/*.sql
var migrationFiles embed.FS

files, err := fs.Sub(migrationFiles, "migrations")
// ...
err = migrate.Run(ctx, pool, migrate.Plan{Schema: "storage", Files: files, EnsureRoles: true})
```

- `callerrole` : exécute du travail dans une transaction avec le rôle de l'appelant (`SET LOCAL ROLE`) et son identité visible par les politiques via `baseveo.user_id()` et `baseveo.role()`, avec un délai par requête. Rien ne fuit vers les autres requêtes du pool.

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
