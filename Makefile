.PHONY: run
run:
	@docker compose up --build

.PHONY: test
test:
	gotestsum --format=testname ./... 

.PHONY: cover
cover:
	go test -coverprofile cover.out -count=1 ./... && go tool cover -html=cover.out -o ./cover.html && xdg-open ./cover.html

.PHONY: build-dev-assets
build-dev-assets:
	go run github.com/jm96441n/assetid@v0.4.0 -source "./ui/static" -output "./ui/dist"

.PHONY: build-assets
build-assets:
	go run github.com/jm96441n/assetid@v0.4.0 -source "./ui/static" -output "./ui/dist" --minify


.PHONY: yolo
yolo:
	@if [ -f ./data/ironscripture.db ]; then \
		sudo rm ./data/ironscripture.db; \
		echo "Database file removed."; \
	else \
		echo "Database file doesn't exist."; \
	fi

### LINT
.PHONY: staticcheck
staticcheck:
	@staticcheck ./...

.PHONY: vet
vet:
	@go vet ./...

.PHONY: check-fmt
check-fmt:
	@GO_FILES=$$(find . -name '*.go' | grep -v '/vendor/'); \
	if [ "$$(gofmt -l $$GO_FILES | wc -l)" -gt 0 ]; then \
		echo "Go files need to be formatted with 'go fmt':"; \
		gofmt -l $$GO_FILES; \
		exit 1; \
	fi

.PHONY: lint
lint: check-fmt vet staticcheck
### INFRA/DEPLOY

.PHONY: pkr
pkr:
	cd ./infra/packer && packer build .

.PHONY: tf-plan
tf-plan:
	cd ./infra/terraform && terraform plan -out=tfplan

.PHONY: tf-apply
tf-apply: tf-plan
	cd ./infra/terraform && terraform apply "tfplan"

.PHONY: deploy
deploy:
	kamal deploy
