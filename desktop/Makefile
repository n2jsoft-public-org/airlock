APP := bin/Airlock.app
# The first Apple Development or Developer ID certificate of the keychain, else ad hoc ("-"). macOS
# refuses native notifications to an ad hoc app: the app then falls back to AppleScript ones.
SIGN ?= $(or $(shell security find-identity -v -p codesigning 2>/dev/null | awk -F'"' '/Apple Development|Developer ID Application/ {print $$2; exit}'),-)
RENDER := bin/render
ICONSET := bin/icon.iconset
# VERSION is the release tag make dist builds (v1.2.3); the bundle shows its numbers (1.2.3).
VERSION ?=
BUNDLE_VERSION := $(or $(shell echo "$(VERSION)" | sed -E 's/^v//; s/[^0-9.].*//'),0.0.0)
DIST := dist
ZIP := $(DIST)/airlock-desktop_$(VERSION)_darwin_universal.zip
# make dist adds the hardened runtime and a secure timestamp, which notarization requires and an ad
# hoc signature takes neither of.
SIGN_FLAGS ?=
# Wails supports macOS 11 and later: the cgo parts of both slices are built for it.
export MACOSX_DEPLOYMENT_TARGET := 11.0

.PHONY: build app bundle dist notarize run test icons clean

build:
	go build -o bin/airlock-desktop .

# A minimal macOS bundle: notifications need a bundle identifier, the Dock its icon.
app: build bundle

# bundle puts bin/airlock-desktop into the app with its icon and version, and signs it.
bundle:
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	cp bin/airlock-desktop $(APP)/Contents/MacOS/
	cp Info.plist $(APP)/Contents/
	plutil -replace CFBundleShortVersionString -string "$(BUNDLE_VERSION)" $(APP)/Contents/Info.plist
	plutil -replace CFBundleVersion -string "$(BUNDLE_VERSION)" $(APP)/Contents/Info.plist
	cp assets/icon.icns $(APP)/Contents/Resources/
	codesign --force $(SIGN_FLAGS) --sign "$(SIGN)" $(APP)

# dist builds the app of release $(VERSION) for Apple silicon and Intel in one universal binary, and
# zips it as the release attaches it (macOS only: Wails needs cgo there).
dist:
	test -n "$(VERSION)" || { echo "make dist needs VERSION, the release tag"; exit 1; }
	mkdir -p bin/arm64 bin/amd64 $(DIST)
	GOARCH=arm64 CGO_ENABLED=1 go build -trimpath -tags production -ldflags "-s -w -X main.releaseVersion=$(VERSION)" -o bin/arm64/airlock-desktop .
	GOARCH=amd64 CGO_ENABLED=1 go build -trimpath -tags production -ldflags "-s -w -X main.releaseVersion=$(VERSION)" -o bin/amd64/airlock-desktop .
	lipo -create -output bin/airlock-desktop bin/arm64/airlock-desktop bin/amd64/airlock-desktop
	$(MAKE) bundle VERSION=$(VERSION) SIGN_FLAGS="$(if $(filter -,$(SIGN)),,--options runtime --timestamp)"
	ditto -c -k --keepParent $(APP) $(ZIP)

# notarize sends the zip of make dist to Apple, staples the ticket to the app and zips it again.
# NOTARY_KEY is the path of the App Store Connect API key (.p8), NOTARY_KEY_ID and NOTARY_ISSUER its ids.
notarize:
	test -n "$(VERSION)" || { echo "make notarize needs VERSION, the release tag"; exit 1; }
	xcrun notarytool submit $(ZIP) --key "$(NOTARY_KEY)" --key-id "$(NOTARY_KEY_ID)" --issuer "$(NOTARY_ISSUER)" --wait
	xcrun stapler staple $(APP)
	ditto -c -k --keepParent $(APP) $(ZIP)

run: app
	open $(APP)

test:
	go test ./...

# icons renders assets/*.svg into the PNGs the app embeds, the bundle's icon.icns and the icon.ico of
# the Windows shortcut. macOS only: AppKit draws them, as it reads SVG.
icons:
	mkdir -p $(ICONSET)
	swiftc -O assets/render.swift -o $(RENDER)
	$(RENDER) assets/icon.svg assets/icon.png 512
	$(RENDER) assets/tray-template.svg assets/tray-template.png 44
	$(RENDER) assets/tray.svg assets/tray.png 64
	for size in 16 32 128 256 512; do \
		$(RENDER) assets/icon.svg $(ICONSET)/icon_$${size}x$${size}.png $$size; \
		$(RENDER) assets/icon.svg $(ICONSET)/icon_$${size}x$${size}@2x.png $$((size * 2)); \
	done
	iconutil -c icns $(ICONSET) -o assets/icon.icns
	sips -s format ico $(ICONSET)/icon_256x256.png --out assets/icon.ico

clean:
	rm -rf bin $(DIST)
