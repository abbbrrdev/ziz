# Ziz — монорепо:
#   server/   Go-сервер: Telegram, WhatsApp, звонки, брони, ИИ, API для компьютеров
#   macos/    Ziz для Mac (Swift): иконка в меню-баре, ⌥Space, панель-остров
#   windows/  Ziz для Windows (Go): иконка в трее, Ctrl+Alt+Space, панель сверху
HOST       ?= botest@100.95.143.21
SERVER_URL ?= $(shell grep -E '^ZIZ_DESKTOP_URL=' server/.env 2>/dev/null | tail -1 | cut -d= -f2-)

.PHONY: test server deploy macos windows

test:      ## проверки сервера и Windows-клиента
	cd server && go vet ./... && go test ./...
	cd windows && GOOS=windows GOARCH=amd64 go vet .

server:    ## собрать сервер для Linux (с WhatsApp) → server/bin/
	$(MAKE) -C server wa-server

deploy:    ## выкатить сервер: make deploy [HOST=user@host]
	cd server && deploy/deploy-server.sh $(HOST)

macos:     ## собрать Ziz для Mac → macos/build/Ziz.app (нужен Xcode)
	macos/build.sh

windows:   ## собрать Ziz для Windows → windows/bin/Ziz.exe (адрес сервера из server/.env)
	@test -n "$(SERVER_URL)" || { echo "задай ZIZ_DESKTOP_URL в server/.env"; exit 1; }
	cd windows && GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w -X main.defaultServer=$(SERVER_URL)" -o bin/Ziz.exe .
	@echo "✅ windows/bin/Ziz.exe (сервер $(SERVER_URL)) — скопируй на компьютер и запусти"
