VERSION := $(shell cat VERSION)
LDFLAGS := -s -w -X main.version=$(VERSION)
OVERLAY = F=$$(sh build/darwin/footprint-overlay.sh .overlay) || exit 1;
INSTALL_DIR ?= /Applications
CODESIGN_IDENTITY ?= -
LAUNCH ?= 1

ifeq ($(shell uname -s),Darwin)
  export CGO_CFLAGS := -mmacosx-version-min=13.0
  export CGO_LDFLAGS := -mmacosx-version-min=13.0
endif

.PHONY: build cli dev app install test bench clean doctor

build:
ifeq ($(shell uname -s),Darwin)
	@$(OVERLAY) CGO_ENABLED=1 go build $$F -tags production -trimpath -ldflags="$(LDFLAGS)" -o dist/prompts .
else
	@go build -tags production -trimpath -ldflags="$(LDFLAGS)" -o dist/prompts .
endif

cli:
	@CGO_ENABLED=0 go build -tags nogui -trimpath -ldflags="$(LDFLAGS)" -o dist/prompts-cli .

dev:
	@go run .

app: build
	@rm -rf dist/Prompts.app dist/prompts.iconset
	@mkdir -p dist/Prompts.app/Contents/MacOS dist/Prompts.app/Contents/Resources dist/prompts.iconset
	@cp dist/prompts dist/Prompts.app/Contents/MacOS/prompts
	@sips -z 16 16 internal/gui/appicon.png --out dist/prompts.iconset/icon_16x16.png >/dev/null
	@sips -z 32 32 internal/gui/appicon.png --out dist/prompts.iconset/icon_16x16@2x.png >/dev/null
	@sips -z 32 32 internal/gui/appicon.png --out dist/prompts.iconset/icon_32x32.png >/dev/null
	@sips -z 64 64 internal/gui/appicon.png --out dist/prompts.iconset/icon_32x32@2x.png >/dev/null
	@sips -z 128 128 internal/gui/appicon.png --out dist/prompts.iconset/icon_128x128.png >/dev/null
	@sips -z 256 256 internal/gui/appicon.png --out dist/prompts.iconset/icon_128x128@2x.png >/dev/null
	@sips -z 256 256 internal/gui/appicon.png --out dist/prompts.iconset/icon_256x256.png >/dev/null
	@iconutil -c icns dist/prompts.iconset -o dist/Prompts.app/Contents/Resources/prompts.icns
	@rm -rf dist/prompts.iconset
	@sed 's/@VERSION@/$(VERSION)/g' build/darwin/Info.plist > dist/Prompts.app/Contents/Info.plist

install: app
	@sh build/darwin/install.sh dist/Prompts.app "$(INSTALL_DIR)" "$(CODESIGN_IDENTITY)" "$(LAUNCH)"

test:
	@go vet ./...
	@go vet -tags nogui ./...
	@go test -race ./...
	@go test -race -tags nogui ./...

bench:
	@go test -bench=. -benchmem ./internal/store/...

clean:
	@rm -rf dist .overlay

doctor:
	@go version
