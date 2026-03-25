IMAGE_NAME ?= nexus_agent
VERSION ?= 1.0.0

.PHONY: help
help:
	@echo "Available targets:"
	@echo "  build           Run build.sh script (uses IMAGE_NAME and VERSION)"
	@echo "  deploy          Run deploy.sh script (uses IMAGE_NAME and VERSION)"
	@echo "  test            Run test.sh script"
	@echo "  swagger         Run swagger-doc.sh script"
	@echo "  profiler        Run profiler.sh script"

.PHONY: build
build:
	@scripts/sh/build.sh $(IMAGE_NAME) $(VERSION)

.PHONY: deploy
deploy:
	@scripts/sh/deploy.sh $(IMAGE_NAME) $(VERSION)

.PHONY: test
test:
	@scripts/sh/test.sh

.PHONY: swagger
swagger:
	@scripts/sh/swagger-doc.sh

.PHONY: profiler
profiler:
	@scripts/sh/profiler.sh
