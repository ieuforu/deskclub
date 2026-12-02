.PHONY: dev build test demo clean

dev:
	node scripts/dev.mjs

build:
	node scripts/embed.mjs
	mkdir -p bin
	cd server && go build -o ../bin/deskclub ./cmd/deskclub

test:
	cd server && go test -v ./...
	pnpm --dir web typecheck
	pnpm --dir web test

demo: build
	./bin/deskclub --demo --addr 127.0.0.1:7788

clean:
	rm -rf bin web/dist
	find server/internal/assets/dist -mindepth 1 ! -name '.gitkeep' -delete
