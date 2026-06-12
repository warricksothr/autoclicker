# Cross-compiled from WSL2/Linux: pure Go, no CGo, no Windows toolchain.
# -H windowsgui is deliberately NOT used: the console subsystem keeps the
# banner, capture logging, -h output, and Ctrl+C working.
ENV := CGO_ENABLED=0 GOOS=windows GOARCH=amd64

.PHONY: build vet smoke clean

build: vet
	$(ENV) go build -trimpath -ldflags="-s -w" -o bin/autoclicker.exe ./cmd/autoclicker

vet:
	$(ENV) go vet ./...

# Runs the exe ON THE WINDOWS HOST via WSL interop. If a Mono/Wine binfmt
# handler shadows .exe (error: "run-detectors: unable to find an
# interpreter"), the /init fallback dispatches interop directly; note /init
# wants argv[0] passed explicitly.
smoke: build
	./bin/autoclicker.exe -h || /init $(CURDIR)/bin/autoclicker.exe autoclicker.exe -h

clean:
	rm -rf bin
