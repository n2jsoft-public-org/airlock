APP := bin/Airlock.app
# The first Apple Development or Developer ID certificate of the keychain, else ad hoc ("-"). macOS
# refuses native notifications to an ad hoc app: the app then falls back to AppleScript ones.
SIGN ?= $(or $(shell security find-identity -v -p codesigning 2>/dev/null | awk -F'"' '/Apple Development|Developer ID Application/ {print $$2; exit}'),-)
RENDER := bin/render
ICONSET := bin/icon.iconset

.PHONY: build app run test icons clean

build:
	go build -o bin/airlock-desktop .

# A minimal macOS bundle: notifications need a bundle identifier, the Dock its icon.
app: build
	mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	cp bin/airlock-desktop $(APP)/Contents/MacOS/
	cp Info.plist $(APP)/Contents/
	cp assets/icon.icns $(APP)/Contents/Resources/
	codesign --force --sign "$(SIGN)" $(APP)

run: app
	open $(APP)

test:
	go test ./...

# icons renders assets/*.svg into the PNGs the app embeds and the bundle's icon.icns. macOS only:
# AppKit draws them, as it reads SVG.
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

clean:
	rm -rf bin
