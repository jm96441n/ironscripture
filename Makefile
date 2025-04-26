.PHONY: run
run:
	@docker compose up

.PHONY: build-assets
build-assets:
	assetid -source "./ui/static" -output "./ui/dist"
