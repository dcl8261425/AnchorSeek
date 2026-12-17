APP_NAME := AnchorSeek
VERSION  := v1.1.0
LDFLAGS  := -s -w

.PHONY: all test build-windows build-macos build-linux build-android-check clean

all: test build-windows build-macos build-linux

test:
	CGO_ENABLED=0 go test -count=1 -v ./...

build-windows:
	@mkdir -p dist
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS) -H=windowsgui" -o dist/$(APP_NAME)-windows-amd64.exe ./cmd/anchorseek-desktop

build-windows-console:
	@mkdir -p dist
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(APP_NAME)-cli-windows-amd64.exe ./cmd/anchorseek-desktop

build-macos:
	@mkdir -p dist
	GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(APP_NAME)-macos-arm64 ./cmd/anchorseek-desktop
	GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(APP_NAME)-macos-amd64 ./cmd/anchorseek-desktop

build-linux:
	@mkdir -p dist
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(APP_NAME)-linux-amd64 ./cmd/anchorseek-desktop

build-android-check:
	GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build ./mobile/...

build-android-aar:
	@mkdir -p android/app/libs
	gomobile bind -target=android -androidapi 26 -o android/app/libs/anchorseek-core.aar ./mobile

clean:
	rm -rf dist android/app/build
