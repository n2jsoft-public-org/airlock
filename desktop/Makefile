APP := bin/Airlock.app
# The first Apple Development or Developer ID certificate of the keychain, else ad hoc ("-"). macOS
# refuses native notifications to an ad hoc app: the app then falls back to AppleScript ones.
SIGN ?= $(or $(shell security find-identity -v -p codesigning 2>/dev/null | awk -F'"' '/Apple Development|Developer ID Application/ {print $$2; exit}'),-)

.PHONY: build app run test clean

build:
	go build -o bin/airlock-desktop .

# A minimal macOS bundle: notifications need a bundle identifier.
app: build
	mkdir -p $(APP)/Contents/MacOS
	cp bin/airlock-desktop $(APP)/Contents/MacOS/
	cp Info.plist $(APP)/Contents/
	codesign --force --sign "$(SIGN)" $(APP)

run: app
	open $(APP)

test:
	go test ./...

clean:
	rm -rf bin
