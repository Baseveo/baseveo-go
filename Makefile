.PHONY: test test-integration lint check

test:
	go test -race ./...

# Needs BASEVEO_GO_TEST_DATABASE_URL pointing at a disposable database, as a superuser:
# the tests create roles and drop the first_service and second_service schemas.
test-integration:
	go test -race -count=1 -tags integration ./...

lint:
	golangci-lint run ./...

check: lint test
