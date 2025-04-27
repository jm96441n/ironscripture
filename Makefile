.PHONY: run
run:
	@docker compose up --build

.PHONY: build-assets
build-assets:
	go run github.com/jm96441n/assetid@latest -source "./ui/static" -output "./ui/dist"

### LINT
.PHONY: staticcheck
staticcheck:
	@staticcheck ./...

.PHONY: vet
vet:
	@go vet ./...

.PHONY: lint
lint: vet staticcheck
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
