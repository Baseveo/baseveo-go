# baseveo-go

Bibliothèque Go partagée par les services de Baseveo et le CLI. Usage dans `README.md`.

## Commandes

- `make test` : tests unitaires, sans base de données
- `make test-integration` : sur un vrai Postgres ; demande `BASEVEO_GO_TEST_DATABASE_URL` vers une base jetable, en superutilisateur
- `make check` : lint et tests unitaires, à lancer avant de rendre une modification
- CI (`.github/workflows/check.yml`, à chaque push sur `main` et pull request) : lint, `make test` et `go build ./...`, puis `make test-integration` sur un Postgres 18 jetable

## Règles

- N'entre ici que du code présent dans au moins trois services, ou nécessaire à plusieurs pour se coordonner (verrou de migration, rôles).
- Toute modification se publie par un tag `vX.Y.Z`, puis chaque service fait `go get`, `go mod tidy` et `go mod vendor`. Pas de changement incompatible sans nouveau tag majeur.
- `migrate/roles.sql` est rejoué à chaque démarrage : il doit rester idempotent.
- Les réponses d'erreur HTTP suivent la décision 0016 : tout code d'erreur commun aux services passe par `httperror` (et `suggest`, `pgcondition`), pas par une copie dans le service.

## Conventions

- Imports groupés stdlib, externes, puis `github.com/baseveo`.
- Tests table-driven avec testify ; tests d'intégration derrière le tag `integration`.
